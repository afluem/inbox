package instance

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Zone is the DNS that the server of a run asks, on a loopback port. It
// answers the records it was given and says that every other name does
// not exist, so a run asks no DNS server of the machine or the network.
type Zone struct {
	Addr string

	udp net.PacketConn
	tcp net.Listener
	mu  sync.Mutex
	txt map[string][]string
	bad map[string]bool

	// under has what every name of a zone answers as its address, as a
	// block list may.
	under map[string]netip.Addr
}

// List is a block list of a run: its zone, and the address that it answers
// to every question.
type List struct {
	Zone   string
	Answer netip.Addr
}

func zone(ctx context.Context) (*Zone, error) {
	var last error
	for range 5 {
		var c net.ListenConfig
		udp, err := c.ListenPacket(ctx, "udp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		tcp, err := c.Listen(ctx, "tcp", udp.LocalAddr().String())
		if err != nil {
			last = errors.Join(err, udp.Close())
			continue
		}
		z := &Zone{Addr: udp.LocalAddr().String(), udp: udp, tcp: tcp, txt: map[string][]string{}, bad: map[string]bool{}, under: map[string]netip.Addr{}}
		go z.packets()
		go z.streams()
		return z, nil
	}
	return nil, last
}

func rooted(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// TXT adds a TXT record to a name.
func (z *Zone) TXT(name, value string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.txt[rooted(name)] = append(z.txt[rooted(name)], value)
}

// Under gives every name of a zone an IPv4 address.
func (z *Zone) Under(name string, address netip.Addr) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.under[rooted(name)] = address
}

// Drop takes the records of a name away.
func (z *Zone) Drop(name string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	delete(z.txt, rooted(name))
}

// Fail makes every question about a name end in an error of the server.
func (z *Zone) Fail(name string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.bad[rooted(name)] = true
}

func (z *Zone) close() {
	_ = z.udp.Close()
	_ = z.tcp.Close()
}

func (z *Zone) packets() {
	b := make([]byte, 4<<10)
	for {
		n, from, err := z.udp.ReadFrom(b)
		if err != nil {
			return
		}
		if answer := z.answer(b[:n]); answer != nil {
			_, _ = z.udp.WriteTo(answer, from)
		}
	}
}

func (z *Zone) streams() {
	for {
		conn, err := z.tcp.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			for {
				var size [2]byte
				if _, err := io.ReadFull(conn, size[:]); err != nil {
					return
				}
				b := make([]byte, binary.BigEndian.Uint16(size[:]))
				if _, err := io.ReadFull(conn, b); err != nil {
					return
				}
				answer := z.answer(b)
				if answer == nil {
					return
				}
				binary.BigEndian.PutUint16(size[:], uint16(len(answer))) //nolint:gosec // G115: an answer is far below 64 KB
				if _, err := conn.Write(append(size[:], answer...)); err != nil {
					return
				}
			}
		}()
	}
}

func (z *Zone) answer(question []byte) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(question)
	if err != nil || h.Response {
		return nil
	}
	q, err := p.Question()
	if err != nil {
		return nil
	}
	name := rooted(q.Name.String())
	z.mu.Lock()
	txt, known := z.txt[name]
	bad := z.bad[name]
	var address netip.Addr
	for zone, a := range z.under {
		if strings.HasSuffix(name, "."+zone) {
			address, known = a, true
		}
	}
	z.mu.Unlock()
	code := dnsmessage.RCodeNameError
	switch {
	case bad:
		code = dnsmessage.RCodeServerFailure
	case known:
		code = dnsmessage.RCodeSuccess
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true, Authoritative: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true, RCode: code})
	b.EnableCompression()
	if b.StartQuestions() != nil || b.Question(q) != nil || b.StartAnswers() != nil {
		return nil
	}
	if code == dnsmessage.RCodeSuccess && q.Type == dnsmessage.TypeTXT {
		for _, value := range txt {
			var parts []string
			for len(value) > 255 {
				parts, value = append(parts, value[:255]), value[255:]
			}
			if b.TXTResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET}, dnsmessage.TXTResource{TXT: append(parts, value)}) != nil {
				return nil
			}
		}
	}
	if code == dnsmessage.RCodeSuccess && q.Type == dnsmessage.TypeA && address.Is4() {
		if b.AResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET}, dnsmessage.AResource{A: address.As4()}) != nil {
			return nil
		}
	}
	out, err := b.Finish()
	if err != nil {
		return nil
	}
	return out
}
