package instance

import (
	"context"
	"io"
	"net"
	"net/textproto"
	"strings"
	"time"
)

// relay is an SMTP server that takes every message and delivers none.
// Without a relay the server refuses mail to other domains before it is
// stored, and an attempt to write there would leave no trace.
func relay(ctx context.Context) (net.Listener, error) {
	var c net.ListenConfig
	l, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go take(conn)
		}
	}()
	return l, nil
}

func take(conn net.Conn) {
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
			if _, err := io.Copy(io.Discard, c.DotReader()); err != nil {
				return
			}
			reply = "250 taken"
		case "QUIT":
			_ = c.PrintfLine("221 bye")
			return
		default:
			reply = "250 fine"
		}
	}
}
