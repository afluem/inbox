// Package clamd asks a ClamAV daemon about a message.
package clamd

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"syscall"
)

const maxReply = 4 << 10

// Scanner is a clamd that listens on a unix socket, when Addr is a path, or
// on a host and a port in a private network.
type Scanner struct{ Addr string }

var errPublic = errors.New("the address of the scanner is not private")

// Private reports whether mail may go to a scanner at an address, which
// gets it without encryption.
func Private(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate()
}

func (s Scanner) dial(ctx context.Context) (net.Conn, error) {
	if strings.HasPrefix(s.Addr, "/") {
		return new(net.Dialer).DialContext(ctx, "unix", s.Addr)
	}
	d := net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(address)
		if err == nil && !Private(at.Addr()) {
			err = errPublic
		}
		return err
	}}
	return d.DialContext(ctx, "tcp", s.Addr)
}

// Scan streams what raw holds to the scanner and answers the name of what
// it found, or "" when it found nothing. It waits until ctx ends.
func (s Scanner) Scan(ctx context.Context, raw io.Reader) (string, error) {
	c, err := s.dial(ctx)
	if errors.Is(err, errPublic) {
		return "", errPublic
	}
	if err != nil {
		return "", errors.New("the scanner could not be reached")
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	sent := send(c, raw)
	reply, err := io.ReadAll(io.LimitReader(c, maxReply))
	if len(reply) > 0 {
		return read(string(reply))
	}
	if err = errors.Join(sent, err); ctx.Err() != nil {
		return "", errors.New("the scanner did not answer in time")
	}
	if err != nil {
		return "", errors.New("the connection to the scanner broke")
	}
	return "", errors.New("the scanner gave no answer")
}

func send(c io.Writer, raw io.Reader) error {
	if _, err := io.WriteString(c, "zINSTREAM\x00"); err != nil {
		return err
	}
	chunk := make([]byte, 4+64<<10)
	for {
		n, err := io.ReadFull(raw, chunk[4:])
		if n > 0 {
			binary.BigEndian.PutUint32(chunk, uint32(n)) //nolint:gosec // G115: at most 64 KB
			if _, err := c.Write(chunk[:4+n]); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	_, err := c.Write(make([]byte, 4))
	return err
}

func read(reply string) (string, error) {
	reply, _, _ = strings.Cut(reply, "\x00")
	_, said, ok := strings.Cut(strings.TrimSpace(reply), ": ")
	name, hit := strings.CutSuffix(said, " FOUND")
	switch {
	case ok && hit && name != "":
		return name, nil
	case ok && said == "OK":
		return "", nil
	}
	return "", fmt.Errorf("the scanner said %.200q", reply)
}
