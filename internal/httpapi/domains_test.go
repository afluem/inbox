package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/afluem/carrier/carriertest"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
)

func TestKeysOfADomain(t *testing.T) {
	t.Parallel()
	const at = "/v1/domains/inbox.example/key"
	i := startWith(t, config.Config{Relay: &config.Relay{Direct: true}})
	i.s.Direct = transport.Direct{Resolver: carriertest.Resolver{}}
	admin, reader := i.browser(), i.join("ravi@example.com", store.RoleReader)
	if r := i.ask(reader, "POST", at, "", ""); r.status != http.StatusForbidden || r.code() != "role_required" {
		t.Errorf("somebody who reads: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "POST", at, i.key(store.AccessManage), ""); r.status != http.StatusForbidden || r.code() != "person_required" {
		t.Errorf("a key: %d %s", r.status, r.body)
	}
	var d Domain
	r := i.ask(admin, "POST", at, "", "")
	if r.into(t, &d); r.status != http.StatusCreated || d.Signing == nil || d.Signing.Selector != "inbox" || d.Signing.Next == nil {
		t.Fatalf("a new key: %d %s", r.status, r.body)
	}
	if n := d.Signing.Next; !strings.HasPrefix(n.Value, "v=DKIM1; k=rsa; p=") || n.Host != "TXT "+n.Selector+"._domainkey.inbox.example" || strings.Contains(strings.ToLower(r.body), "sealed") {
		t.Errorf("the answer is %s", r.body)
	}
	if r := i.ask(admin, "POST", at, "", ""); r.status != http.StatusConflict || r.code() != "key_pending" {
		t.Errorf("another one: %d %s", r.status, r.body)
	}
	if r := i.ask(admin, "DELETE", at, "", ""); r.status != http.StatusNoContent {
		t.Errorf("forget it: %d %s", r.status, r.body)
	}
	if r := i.ask(admin, "DELETE", at, "", ""); r.status != http.StatusNotFound {
		t.Errorf("forget it again: %d %s", r.status, r.body)
	}
	relayed := start(t)
	if r := relayed.ask(relayed.browser(), "POST", at, "", ""); r.status != http.StatusConflict || r.code() != "not_direct" {
		t.Errorf("with a relay: %d %s", r.status, r.body)
	}
}
