package instance

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
)

func TestZone(t *testing.T) {
	z, err := zone(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer z.close()
	long := strings.Repeat("k", 700)
	z.TXT("_dmarc.Partner.test.", "v=DMARC1; p=reject")
	z.TXT("key.partner.test", long)
	z.Fail("_dmarc.broken.test")
	z.TXT("_dmarc.dropped.test", "v=DMARC1; p=reject")
	z.Drop("_dmarc.Dropped.test")
	for _, network := range []string{"udp", "tcp"} {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, z.Addr)
		}}
		if got, err := r.LookupTXT(t.Context(), "_dmarc.partner.test."); err != nil || len(got) != 1 || got[0] != "v=DMARC1; p=reject" {
			t.Errorf("%s, a record: %q, %v", network, got, err)
		}
		if got, err := r.LookupTXT(t.Context(), "key.partner.test."); err != nil || len(got) != 1 || got[0] != long {
			t.Errorf("%s, a long record: %d, %v", network, len(got), err)
		}
		var dns *net.DNSError
		for _, name := range []string{"_dmarc.elsewhere.test.", "_dmarc.dropped.test."} {
			if _, err := r.LookupTXT(t.Context(), name); !errors.As(err, &dns) || !dns.IsNotFound {
				t.Errorf("%s, %s, which has no record: %v", network, name, err)
			}
		}
		if _, err := r.LookupMX(t.Context(), "key.partner.test."); !errors.As(err, &dns) || !dns.IsNotFound {
			t.Errorf("%s, another kind of record: %v", network, err)
		}
		if _, err := r.LookupTXT(t.Context(), "_dmarc.broken.test."); !errors.As(err, &dns) || dns.IsNotFound {
			t.Errorf("%s, a name that fails: %v", network, err)
		}
	}
}
