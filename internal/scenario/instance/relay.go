package instance

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"sync"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

// taker is an SMTP server that takes every message, delivers none and keeps
// each as it came, by its Message-ID. Without a relay the server refuses
// mail to other domains before it is stored, and an attempt to write there
// would leave no trace.
type taker struct {
	net.Listener

	mu   sync.Mutex
	took map[string][]byte
}

func relay(ctx context.Context) (*taker, error) {
	var c net.ListenConfig
	l, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	t := &taker{Listener: l, took: map[string][]byte{}}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go t.take(conn)
		}
	}()
	return t, nil
}

func (t *taker) keep(raw []byte) {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.took[strings.Trim(m.Header.Get("Message-Id"), "<>")] = raw
}

// message answers what the relay got of a message, or nil when it got
// nothing.
func (t *taker) message(id string) (*Leaving, error) {
	t.mu.Lock()
	raw := t.took[id]
	t.mu.Unlock()
	if raw == nil {
		return nil, nil
	}
	head, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	l := &Leaving{Head: head.Header}
	for {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return l, nil
		}
		if err != nil {
			return nil, err
		}
		h, ok := p.Header.(*gomail.InlineHeader)
		if !ok {
			continue
		}
		b, err := io.ReadAll(p.Body)
		if err != nil {
			return nil, err
		}
		if kind, _, _ := h.ContentType(); kind == "text/html" {
			l.HTML += string(b)
		} else {
			l.Text += string(b)
		}
	}
}

func (t *taker) take(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	c := textproto.NewConn(conn)
	reply := "220 relay.test ESMTP"
	for {
		if c.PrintfLine("%s", reply) != nil {
			return
		}
		line, err := c.ReadLine()
		if err != nil {
			return
		}
		verb, _, _ := strings.Cut(strings.ToUpper(line), " ")
		switch verb {
		case "DATA":
			if c.PrintfLine("354 go on") != nil {
				return
			}
			raw, err := io.ReadAll(c.DotReader())
			if err != nil {
				return
			}
			t.keep(raw)
			reply = "250 taken"
		case "QUIT":
			_ = c.PrintfLine("221 bye")
			return
		default:
			reply = "250 fine"
		}
	}
}
