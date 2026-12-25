// Package clamdtest runs a virus scanner that finds what it is told to, for
// tests and sample mail.
package clamdtest

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
)

// Start answers the address of a scanner on this machine, which answers
// each message with what says answers, such as "stream: OK". It runs until
// stop.
func Start(ctx context.Context, says func(mail string) string) (addr string, stop func(), err error) {
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if mail, ok := stream(bufio.NewReader(c)); ok {
					_, _ = io.WriteString(c, says(mail)+"\x00")
				}
			}()
		}
	}()
	return l.Addr().String(), func() { _ = l.Close() }, nil
}

func stream(r *bufio.Reader) (string, bool) {
	if command, err := r.ReadString(0); err != nil || command != "zINSTREAM\x00" {
		return "", false
	}
	var mail strings.Builder
	for {
		var n uint32
		if err := binary.Read(r, binary.BigEndian, &n); err != nil {
			return "", false
		}
		if n == 0 {
			return mail.String(), true
		}
		if _, err := io.CopyN(&mail, r, int64(n)); err != nil {
			return "", false
		}
	}
}
