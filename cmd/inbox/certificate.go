package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

// retries are the waits between requests for a first certificate. The
// last one repeats. Let's Encrypt refuses a name for a while after five
// failures in an hour, and gives one back every 12 minutes.
var retries = []time.Duration{2 * time.Minute, 10 * time.Minute, 15 * time.Minute}

var errNoCertificate = errors.New("the instance has no certificate yet")

// certificates gets the certificate of the instance and renews it. Only
// Obtain asks for the first one, so connections that arrive before the
// name points here do not use up the failures the authority allows.
type certificates struct {
	host     string
	manager  *autocert.Manager
	get      func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	fallback *tls.Config
	open     atomic.Bool
	ready    atomic.Bool
}

func newCertificates(host, dataDir string, fallback *tls.Config) *certificates {
	c := &certificates{host: host, fallback: fallback}
	c.manager = &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(filepath.Join(dataDir, "certificates")), HostPolicy: c.policy}
	c.get = c.manager.GetCertificate
	return c
}

func (c *certificates) policy(ctx context.Context, host string) error {
	if !c.open.Load() {
		return errNoCertificate
	}
	return autocert.HostWhitelist(c.host)(ctx, host)
}

// hello is what a client that knows elliptic curves asks for.
func (c *certificates) hello() *tls.ClientHelloInfo {
	return &tls.ClientHelloInfo{
		ServerName: c.host, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}, SupportedCurves: []tls.CurveID{tls.CurveP256},
		CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
	}
}

// Obtain asks for the certificate until there is one.
func (c *certificates) Obtain(ctx context.Context, log *slog.Logger) {
	for n := 0; ; n++ {
		c.open.Store(true)
		done := make(chan error, 1)
		go func() {
			_, err := c.get(c.hello())
			done <- err
		}()
		var err error
		select {
		case <-ctx.Done():
			return
		case err = <-done:
		}
		if err == nil {
			c.ready.Store(true)
			return
		}
		c.open.Store(false)
		wait := retries[min(n, len(retries)-1)]
		log.WarnContext(ctx, "no certificate yet: "+c.host+" must point to this server, with ports 80 and 443 open", "retry_in", wait, "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Mail is the TLS configuration of the SMTP server. Senders encrypt
// without checking the name, so it has a certificate of its own to show
// until there is a public one.
func (c *certificates) Mail() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		if c.ready.Load() {
			if got, err := c.get(c.hello()); err == nil {
				return got, nil
			}
		}
		return &c.fallback.Certificates[0], nil
	}}
}

// Plain serves port 80: the challenges of the authority, the health check,
// and a redirect for the rest.
func (c *certificates) Plain(h http.Handler) http.Handler {
	return c.manager.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			h.ServeHTTP(w, r)
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			http.Redirect(w, r, "https://"+c.host+r.URL.RequestURI(), http.StatusFound) //nolint:gosec // G710: the host is the instance's own
		default:
			http.Error(w, "use https", http.StatusBadRequest)
		}
	}))
}
