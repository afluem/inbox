package main

import (
	"crypto/tls"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestObtainWaitsBetweenFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		own, err := selfSigned("inbox.example.com")
		if err != nil {
			t.Fatal(err)
		}
		c := newCertificates("inbox.example.com", t.TempDir(), own)
		var public tls.Certificate
		var asked []time.Duration
		start := time.Now()
		c.get = func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if err := c.policy(t.Context(), h.ServerName); err != nil {
				return nil, err
			}
			if c.ready.Load() {
				return &public, nil
			}
			asked = append(asked, time.Since(start))
			if len(asked) < 5 {
				return nil, errors.New("connection refused")
			}
			return &public, nil
		}
		shown := func() *tls.Certificate {
			got, err := c.Mail().GetCertificate(&tls.ClientHelloInfo{})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		done := make(chan struct{})
		go func() { defer close(done); c.Obtain(t.Context(), slog.New(slog.DiscardHandler)) }()
		time.Sleep(time.Minute)
		if err := c.policy(t.Context(), "inbox.example.com"); !errors.Is(err, errNoCertificate) {
			t.Errorf("a connection between two requests may ask for a certificate: %v", err)
		}
		if shown() != &own.Certificates[0] {
			t.Error("SMTP does not show its own certificate before there is a public one")
		}
		<-done
		for n, want := range []time.Duration{0, 2 * time.Minute, 12 * time.Minute, 27 * time.Minute, 42 * time.Minute} {
			if n >= len(asked) || asked[n] != want {
				t.Fatalf("asked after %v, want %v at %d", asked, want, n)
			}
		}
		if shown() != &public {
			t.Error("SMTP does not show the public certificate")
		}
		if err := c.policy(t.Context(), "other.example.com"); err == nil {
			t.Error("a certificate for another name is allowed")
		}
	})
}

func TestPlain(t *testing.T) {
	own, err := selfSigned("inbox.example.com")
	if err != nil {
		t.Fatal(err)
	}
	h := newCertificates("inbox.example.com", t.TempDir(), own).Plain(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	for name, tt := range map[string]struct {
		method, path, location string
		status                 int
	}{
		"health":    {"GET", "/healthz", "", 200},
		"page":      {"GET", "/inboxes?q=1", "https://inbox.example.com/inboxes?q=1", 302},
		"api":       {"POST", "/v1/messages", "", 400},
		"challenge": {"GET", "/.well-known/acme-challenge/unknown", "", 403},
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tt.method, "http://192.0.2.1"+tt.path, nil))
			if w.Code != tt.status || w.Header().Get("Location") != tt.location {
				t.Errorf("answered %d to %q, want %d to %q", w.Code, w.Header().Get("Location"), tt.status, tt.location)
			}
		})
	}
}
