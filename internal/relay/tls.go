package relay

import (
	"crypto/tls"
	"net"

	"github.com/afluem/inbox/internal/config"
)

func tlsClient(conn net.Conn, r config.Relay) *tls.Conn { return tls.Client(conn, r.TLS()) }
