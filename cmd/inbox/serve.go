package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/carrier"

	"github.com/afluem/inbox/internal/blob"
	"github.com/afluem/inbox/internal/blocklist"
	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/httpapi"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/relay"
	"github.com/afluem/inbox/internal/smtpd"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
	"github.com/afluem/inbox/internal/webhook"
)

const (
	shutdownTimeout = 20 * time.Second
	slowStart       = 5 * time.Second
)

func open(ctx context.Context, cfg config.Config, log *slog.Logger) (*inbox.Service, func() error, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, err
	}
	key, err := secretKey(cfg)
	if err != nil {
		return nil, nil, err
	}
	db, err := store.Open(ctx, filepath.Join(cfg.DataDir, "inbox.db"))
	if err != nil {
		return nil, nil, err
	}
	blobs, err := blob.Open(filepath.Join(cfg.DataDir, "messages"))
	if err != nil {
		return nil, nil, errors.Join(err, db.Close())
	}
	dns := mailauth.Resolver{Resolver: net.DefaultResolver}
	if cfg.DNS != "" {
		dns.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, cfg.DNS)
		}}
	}
	service := inbox.New(db, blobs, cfg, mailauth.Checker{DNS: dns, Timeout: 15 * time.Second}, key, log)
	service.Direct = transport.Direct{
		Resolver: dns, Dialer: carrier.Dialer{HELO: cfg.Hostname},
		Policies: &transport.Policies{DB: db, Resolver: dns, Log: log, Now: service.Now},
	}
	service.Addresses = inbox.Machine
	service.Lists = blocklist.New(dns, cfg.BlockLists, log)
	service.Ask = webhook.Ask(webhook.Client(cfg.PrivateWebhooks), service.Now)
	return service, db.Close, nil
}

// secretKey answers the key of the instance: INBOX_SECRET_KEY, or the one
// it keeps in its data directory, made on the first run.
func secretKey(cfg config.Config) ([]byte, error) {
	if cfg.SecretKey != "" {
		return []byte(cfg.SecretKey), nil
	}
	path := filepath.Join(cfg.DataDir, "secret.key")
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the data directory
	if err == nil {
		return []byte(strings.TrimSpace(string(b))), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	key := hex.EncodeToString(raw)
	return []byte(key), os.WriteFile(path, []byte(key+"\n"), 0o600)
}

func serve(ctx context.Context, cfg config.Config) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slow := time.AfterFunc(slowStart, func() {
		log.Warn("still starting; a large database or a busy disk takes longer", "data", cfg.DataDir)
	})
	defer slow.Stop()
	service, closeDB, err := open(ctx, cfg, log)
	if err != nil {
		return err
	}
	log = slog.New(metrics.Errors(log.Handler(), service.Counts.Errors))
	service.Log = log
	setupCode, err := service.Start(ctx)
	if err != nil {
		return errors.Join(err, closeDB())
	}
	handler, err := httpapi.New(service, version, log)
	if err != nil {
		return errors.Join(err, closeDB())
	}
	err = listen(ctx, cfg, service, handler, log, func() {
		slow.Stop()
		welcome(cfg, service.Relay(), setupCode)
	})
	return errors.Join(err, closeDB())
}

// bind listens on every address, or on none. Settings names, for an
// address, the setting that moves it.
func bind(ctx context.Context, settings map[string]string, addrs ...string) ([]net.Listener, error) {
	var (
		config  net.ListenConfig
		open    []net.Listener
		problem error
	)
	for _, addr := range addrs {
		l, err := config.Listen(ctx, "tcp", addr)
		switch {
		case errors.Is(err, syscall.EADDRINUSE) && settings[addr] != "":
			problem = errors.Join(problem, fmt.Errorf("%s is in use by another program; set %s to another address", addr, settings[addr]))
			continue
		case errors.Is(err, syscall.EADDRINUSE):
			problem = errors.Join(problem, fmt.Errorf("%s is in use by another program; stop it, or set INBOX_TLS=off and INBOX_HTTP_ADDR when a proxy has the port", addr))
			continue
		case err != nil:
			problem = errors.Join(problem, fmt.Errorf("%w; %s/configuration.md has the ports", err, httpapi.Docs(version)))
			continue
		}
		open = append(open, l)
	}
	if problem != nil {
		for _, l := range open {
			_ = l.Close()
		}
		return nil, problem
	}
	return open, nil
}

// listen serves until ctx ends. At the end it closes the listener for mail
// itself: Shutdown misses one that Serve has not taken yet, and that Serve
// would never end.
func listen(ctx context.Context, cfg config.Config, service *inbox.Service, handler http.Handler, log *slog.Logger, ready func()) error {
	mailTLS, err := selfSigned(cfg.Hostname)
	if err != nil {
		return err
	}
	addrs := []string{cfg.SMTPAddr, cfg.HTTPAddr}
	if cfg.TLS {
		addrs = []string{cfg.SMTPAddr, ":443", ":80"}
	}
	open, err := bind(ctx, map[string]string{cfg.SMTPAddr: "INBOX_SMTP_ADDR", cfg.HTTPAddr: "INBOX_HTTP_ADDR"}, addrs...)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		problem error
	)
	fail := func(err error) {
		if err != nil {
			mu.Lock()
			problem = errors.Join(problem, err)
			mu.Unlock()
			stop()
		}
	}
	serveHTTP := func(l net.Listener, h http.Handler, t *tls.Config) *http.Server {
		srv := &http.Server{
			Handler: h, TLSConfig: t, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 5 * time.Minute, WriteTimeout: 6 * time.Minute, IdleTimeout: 2 * time.Minute,
			MaxHeaderBytes: 64 << 10, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug),
		}
		wg.Go(func() {
			var err error
			if t != nil {
				err = srv.ServeTLS(l, "", "")
			} else {
				err = srv.Serve(l)
			}
			if !errors.Is(err, http.ErrServerClosed) {
				fail(err)
			}
		})
		return srv
	}

	var web []*http.Server
	if cfg.TLS {
		c := newCertificates(cfg.Hostname, cfg.DataDir, mailTLS)
		web = append(web, serveHTTP(open[1], handler, c.manager.TLSConfig()), serveHTTP(open[2], c.Plain(handler), nil))
		mailTLS = c.Mail()
		wg.Go(func() { c.Obtain(ctx, log) })
	} else {
		web = append(web, serveHTTP(open[1], handler, nil))
	}
	mail := smtpd.New(service, mailTLS, log)
	wg.Go(func() {
		if err := mail.Serve(smtpd.Limit(open[0])); !errors.Is(err, smtp.ErrServerClosed) && ctx.Err() == nil {
			fail(err)
		}
	})
	wg.Go(func() { fail(relay.Worker{Service: service, Log: log, Interval: 5 * time.Second}.Run(ctx)) })
	wg.Go(func() {
		fail(webhook.Worker{Service: service, Client: webhook.Client(cfg.PrivateWebhooks), Log: log, Interval: 5 * time.Second}.Run(ctx))
	})
	wg.Go(func() { service.Lists.Run(ctx) })
	wg.Go(func() { service.KeepIndexed(ctx, time.Minute) })
	wg.Go(func() { service.KeepChecked(ctx, time.Minute) })
	wg.Go(func() { clean(ctx, service, log) })
	if ctx.Err() == nil {
		ready()
	}
	<-ctx.Done()
	service.Drain()
	end, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	for _, srv := range web {
		if err := srv.Shutdown(end); err != nil {
			_ = srv.Close()
		}
	}
	if err := mail.Shutdown(end); err != nil {
		_ = mail.Close()
	}
	_ = open[0].Close()
	wg.Wait()
	return problem
}

func clean(ctx context.Context, service *inbox.Service, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := service.Clean(ctx); err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, "cleaning", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func welcome(cfg config.Config, relay *config.Relay, setupCode string) {
	sends := "nothing outside this instance until you choose how, in the console"
	switch {
	case relay == nil:
	case relay.Direct:
		sends = "straight to the servers of the recipients"
	default:
		sends = "through " + relay.Addr
	}
	fmt.Fprintf(os.Stderr, "\n  Console   %s\n  Agents    %s/mcp   (Connect agent, on the Agents page, has the command for your client)\n  Receives  mail for @%s on %s\n  Sends     %s\n", cfg.PublicURL, cfg.PublicURL, cfg.Hostname, cfg.SMTPAddr, sends)
	if setupCode != "" {
		fmt.Fprintf(os.Stderr, "\n  Create your account: %s/setup#%s\n", cfg.PublicURL, setupCode)
	}
	fmt.Fprintln(os.Stderr)
}

// selfSigned makes a certificate for STARTTLS while there is no public
// one. Sending servers encrypt to it without checking who it names.
func selfSigned(host string) (*tls.Config, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: host}, DNSNames: []string{host}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(5, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, nil
}

func resetPassword(ctx context.Context, cfg config.Config, email string) error {
	service, closeDB, err := open(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, "New password: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return errors.Join(err, closeDB())
	}
	if err := service.ResetPassword(ctx, email, strings.TrimRight(line, "\r\n")); err != nil {
		return errors.Join(err, closeDB())
	}
	fmt.Fprintln(os.Stderr, "Changed. Every session of "+email+" is logged out.")
	return closeDB()
}

func healthcheck(ctx context.Context, cfg config.Config) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	port := "80"
	if !cfg.TLS {
		_, p, err := net.SplitHostPort(cfg.HTTPAddr)
		if err != nil {
			return err
		}
		port = p
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+port+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("nothing answers at localhost:%s; is the instance running with the same INBOX_HTTP_ADDR?", port)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the instance answered %s", resp.Status)
	}
	return nil
}
