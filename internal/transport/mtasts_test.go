package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/afluem/carrier/carriertest"

	"github.com/afluem/inbox/internal/store"
)

const enforced = "version: STSv1\r\nmode: enforce\r\nmx: mx.example\r\nmax_age: 604800\r\n"

type names struct {
	carriertest.Resolver
	txt map[string]string
}

func (n names) LookupTXT(_ context.Context, name string) ([]string, error) {
	if v, ok := n.txt[name]; ok {
		return strings.Split(v, "\n"), nil
	}
	return nil, carriertest.NotFound(name)
}

// site is the server of the policy of example.com.
type site struct {
	policy  string
	kind    string
	status  int
	fetched int
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.fetched++
	if r.Host != "mta-sts.example.com" || r.URL.Path != "/.well-known/mta-sts.txt" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", s.kind)
	w.Header().Set("Location", "https://mta-sts.example.com/other")
	w.WriteHeader(s.status)
	_, _ = io.WriteString(w, s.policy)
}

// verified answers a way to example.com, whose policy is on a server of its
// own, and the log.
func verified(t *testing.T, mx *carriertest.MX, s *site) (Direct, names, *bytes.Buffer) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "inbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	web := httptest.NewUnstartedServer(s)
	config, roots := carriertest.Certificate(t, "mta-sts.example.com", time.Now().Add(time.Hour))
	web.TLS = config
	web.StartTLS()
	t.Cleanup(web.Close)
	d := direct(mx, "example.com")
	n := names{txt: map[string]string{"_mta-sts.example.com": "v=STSv1; id=1;"}}
	n.Resolver, _ = d.Resolver.(carriertest.Resolver)
	n.IP["mta-sts.example.com"] = []netip.Addr{netip.MustParseAddr("192.0.2.5")}
	d.Resolver = n
	log := &bytes.Buffer{}
	d.Policies = &Policies{
		DB: db, Resolver: n, Log: slog.New(slog.NewTextHandler(log, nil)), Now: time.Now, Allowed: carriertest.AnyDestination, Roots: roots,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "192.0.2.5:443" {
				t.Errorf("connects to %s for the policy", address)
			}
			return new(net.Dialer).DialContext(ctx, network, web.Listener.Addr().String())
		},
	}
	return d, n, log
}

func plainSite(policy string) *site {
	return &site{policy: policy, kind: "text/plain", status: http.StatusOK}
}

func hand(t *testing.T, d Direct) error {
	t.Helper()
	res, err := d.Send(t.Context(), "a@inbox.example", []string{"ana@example.com"}, []byte("Subject: x\r\n\r\nhi\r\n"))
	if (err == nil) != (len(res.Done) == 1) || len(res.Refused) != 0 {
		t.Errorf("neither taken nor for later: %+v, %v", res, err)
	}
	return err
}

func TestEnforcedPolicy(t *testing.T) {
	soon := time.Now().Add(time.Hour)
	good, roots := carriertest.Certificate(t, "mx.example", soon)
	other, _ := carriertest.Certificate(t, "mx.example", soon)
	wrong, wrongRoots := carriertest.Certificate(t, "mail.example", soon)
	old, oldRoots := carriertest.Certificate(t, "mx.example", time.Now().Add(-time.Hour))
	for _, tc := range []struct {
		name   string
		tls    *tls.Config
		roots  *x509.CertPool
		policy string
		want   string
	}{
		{"verifies", good, roots, enforced, ""},
		{"an authority nobody trusts", other, roots, enforced, "mx.example does not hold"},
		{"another name", wrong, wrongRoots, enforced, "mx.example does not hold"},
		{"expired", old, oldRoots, enforced, "mx.example does not hold"},
		{"no TLS", nil, nil, enforced, "mx.example offers none"},
		{"a server that is not named", good, roots, strings.Replace(enforced, "mx.example", "*.mx.example", 1), "names none of its mail servers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mx := carriertest.NewMX(t, func(m *carriertest.MX) { m.TLS = tc.tls })
			d, _, _ := verified(t, mx, plainSite(tc.policy))
			d.Dialer.RootCAs = tc.roots
			err := hand(t, d)
			if (tc.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
			if tc.want != "" && (len(mx.Messages()) != 0 || mx.Count("MAIL") != 0) {
				t.Error("the message left without verified TLS")
			}
		})
	}
}

func TestPolicyInTesting(t *testing.T) {
	mx := carriertest.NewMX(t)
	d, _, log := verified(t, mx, plainSite(strings.Replace(enforced, "enforce", "testing", 1)))
	if err := hand(t, d); err != nil || len(mx.Messages()) != 1 {
		t.Errorf("a policy in testing keeps the mail: %v", err)
	}
	if !strings.Contains(log.String(), "would refuse its server") || !strings.Contains(log.String(), "server=mx.example") {
		t.Errorf("the log says %q", log)
	}
}

func TestPolicyIsKept(t *testing.T) {
	mx := carriertest.NewMX(t)
	s := plainSite(enforced)
	d, n, _ := verified(t, mx, s)
	now := time.Now()
	d.Policies.Now = func() time.Time { return now }
	step := func(name string, fetched int, stopped bool) {
		t.Helper()
		if err := hand(t, d); (err != nil) != stopped || s.fetched != fetched {
			t.Errorf("%s: %v, fetched %d times, want %d", name, err, s.fetched, fetched)
		}
	}
	step("the first message", 1, true)
	step("the next one", 1, true)
	n.txt["_mta-sts.example.com"] = "v=STSv1; id=2"
	s.status = http.StatusServiceUnavailable
	step("a server that is down", 2, true)
	step("right after", 2, true)
	now = now.Add(policyPause)
	step("later", 3, true)
	delete(n.txt, "_mta-sts.example.com")
	step("no announcement", 3, true)
	now = now.Add(7 * 24 * time.Hour)
	step("an expired policy", 3, false)
	n.txt["_mta-sts.example.com"] = "v=STSv1; id=3"
	s.status = http.StatusOK
	step("back", 4, true)
	now = now.Add(policyRefresh)
	step("a day later", 5, true)
	s.policy = "version: STSv1\nmode: none\nmax_age: 86400\n"
	n.txt["_mta-sts.example.com"] = "v=STSv1; id=4"
	step("taken back", 6, false)
	step("and known", 6, false)
}

func TestPolicyFetchIsStrict(t *testing.T) {
	for name, change := range map[string]func(*site, *Direct, names){
		"a redirect":            func(s *site, _ *Direct, _ names) { s.status = http.StatusFound },
		"a page":                func(s *site, _ *Direct, _ names) { s.kind = "text/html" },
		"a long file":           func(s *site, _ *Direct, _ names) { s.policy += strings.Repeat("x", policyBytes) },
		"no mail server":        func(s *site, _ *Direct, _ names) { s.policy = strings.Replace(enforced, "mx:", "my:", 1) },
		"no mode":               func(s *site, _ *Direct, _ names) { s.policy = strings.Replace(enforced, "enforce", "force", 1) },
		"no age":                func(s *site, _ *Direct, _ names) { s.policy = strings.Replace(enforced, "604800", "-1", 1) },
		"another version":       func(s *site, _ *Direct, _ names) { s.policy = strings.Replace(enforced, "STSv1", "STSv2", 1) },
		"a certificate unknown": func(_ *site, d *Direct, _ names) { d.Policies.Roots = nil },
		"a private address": func(_ *site, d *Direct, n names) {
			d.Policies.Allowed = nil
			n.IP["mta-sts.example.com"] = []netip.Addr{netip.MustParseAddr("169.254.169.254")}
		},
		"two announcements": func(_ *site, _ *Direct, n names) {
			n.txt["_mta-sts.example.com"] = "v=STSv1; id=1\nv=STSv1; id=2"
		},
		"an id that is none": func(_ *site, _ *Direct, n names) { n.txt["_mta-sts.example.com"] = "v=STSv1; id=a-b" },
	} {
		t.Run(name, func(t *testing.T) {
			mx := carriertest.NewMX(t)
			s := plainSite(enforced)
			d, n, _ := verified(t, mx, s)
			change(s, &d, n)
			if policy, err := d.Policies.For(t.Context(), "example.com"); policy != nil || err != nil {
				t.Errorf("got %+v, %v", policy, err)
			}
			if s.fetched > 1 {
				t.Errorf("asked %d times", s.fetched)
			}
			if err := hand(t, d); err != nil {
				t.Errorf("a domain without a policy: %v", err)
			}
		})
	}
}

func TestParsePolicy(t *testing.T) {
	policy, lasts, err := parsePolicy("1", "version: STSv1\nmode: testing\nmode: enforce\nmx: mx.example\nmx:*.example.net\nnew: x\nmax_age: 99999999999\n")
	if err != nil || policy.Enforce || len(policy.MX) != 2 || !policy.Matches("a.example.net") || lasts != policyLongest {
		t.Errorf("got %+v for %s, %v", policy, lasts, err)
	}
}
