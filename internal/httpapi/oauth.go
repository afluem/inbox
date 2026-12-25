package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	scope         = "mcp"
	consentPath   = "/authorize"
	oauthBody     = 16 << 10
	maxRedirects  = 10
	maxURILen     = 2000
	maxClientName = 100
)

var (
	challenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	verifier  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
	uriScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)
	unsafe    = []string{"javascript", "data", "file", "vbscript", "about", "blob", "ftp", "ws", "wss"}
)

type oauthError struct {
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
}

func (e oauthError) params() url.Values {
	return url.Values{"error": {e.Code}, "error_description": {e.Description}}
}

func (s *server) resource() string { return s.Config.PublicURL + "/mcp" }

func (s *server) oauth(mux *http.ServeMux) {
	mux.HandleFunc("GET /oauth/authorize", s.authorize)
	mux.HandleFunc("/oauth/token", s.cross(s.token))
	// The MCP SDK for Python renews a stored sign-in here, without a look at the metadata.
	mux.HandleFunc("POST /token", s.cross(s.token))
	mux.HandleFunc("/oauth/register", s.cross(s.register))
	mux.HandleFunc("/oauth/revoke", s.cross(s.revoke))
	server := map[string]any{
		"issuer": s.Config.PublicURL, "authorization_endpoint": s.Config.PublicURL + "/oauth/authorize", "token_endpoint": s.Config.PublicURL + "/oauth/token",
		"registration_endpoint": s.Config.PublicURL + "/oauth/register", "revocation_endpoint": s.Config.PublicURL + "/oauth/revoke",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"},
		"revocation_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": []string{scope}, "authorization_response_iss_parameter_supported": true,
	}
	resource := map[string]any{
		"resource": s.resource(), "authorization_servers": []string{s.Config.PublicURL}, "bearer_methods_supported": []string{"header"}, "scopes_supported": []string{scope}, "resource_name": "Inbox",
	}
	for path, body := range map[string]any{
		"/.well-known/oauth-authorization-server": server, "/.well-known/oauth-authorization-server/mcp": server,
		"/.well-known/oauth-protected-resource": resource, "/.well-known/oauth-protected-resource/mcp": resource,
	} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			writeJSON(w, http.StatusOK, body)
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeOAuthError(w http.ResponseWriter, code, description string) {
	status := http.StatusBadRequest
	if code == "invalid_client" {
		status = http.StatusUnauthorized
	}
	writeJSON(w, status, oauthError{code, description})
}

// cross lets a client in a browser call an endpoint that needs no cookie.
func (s *server) cross(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		switch r.Method {
		case http.MethodOptions:
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, MCP-Protocol-Version")
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, oauthBody)
			h(w, r)
		default:
			w.Header().Set("Allow", "POST, OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func (s *server) unavailable(ctx context.Context, w http.ResponseWriter, err error) {
	s.log.ErrorContext(ctx, "oauth", "error", err)
	writeJSON(w, http.StatusInternalServerError, oauthError{"server_error", ""})
}

// Authorization is what a client asks for (RFC 6749 section 4.1.1).
type Authorization struct {
	ClientID    string `json:"client_id" doc:"The client"`
	RedirectURI string `json:"redirect_uri" doc:"Where the browser goes next"`
	Challenge   string `json:"code_challenge" doc:"The PKCE challenge"`
	Method      string `json:"code_challenge_method" doc:"S256"`
	Scope       string `json:"scope,omitempty" doc:"mcp"`
	Resource    string `json:"resource,omitempty" doc:"The MCP server"`
	State       string `json:"state,omitempty" doc:"Handed back to the client"`
}

func (s *server) wrong(a Authorization) *oauthError {
	switch {
	case a.Method != "S256" || !challenge.MatchString(a.Challenge):
		return &oauthError{"invalid_request", "code_challenge must be a base64url SHA-256 and code_challenge_method S256"}
	case a.Resource != "" && strings.TrimSuffix(a.Resource, "/") != s.resource() && strings.TrimSuffix(a.Resource, "/") != s.Config.PublicURL:
		return &oauthError{"invalid_target", "the only resource is " + s.resource()}
	}
	for asked := range strings.FieldsSeq(a.Scope) {
		if asked != scope {
			return &oauthError{"invalid_scope", "the only scope is mcp"}
		}
	}
	return nil
}

func (s *server) back(a Authorization, params url.Values) string {
	u, err := url.Parse(a.RedirectURI)
	if err != nil {
		return a.RedirectURI
	}
	q := u.Query()
	for k, v := range params {
		q[k] = v
	}
	if a.State != "" {
		q.Set("state", a.State)
	}
	q.Set("iss", s.Config.PublicURL)
	u.RawQuery = q.Encode()
	return u.String()
}

// authorize sends the browser to the consent page, which also shows what
// is wrong with a request. Anyone may register a client, so the browser
// goes to the address a client chose only after a person answers (RFC
// 9700 section 4.11.2).
func (s *server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := Authorization{q.Get("client_id"), q.Get("redirect_uri"), q.Get("code_challenge"), q.Get("code_challenge_method"), q.Get("scope"), q.Get("resource"), q.Get("state")}
	refuse := func(code string) { http.Redirect(w, r, consentPath+"?error="+code, http.StatusFound) }
	_, err := s.Client(r.Context(), a.ClientID, a.RedirectURI)
	switch {
	case errors.Is(err, inbox.ErrUnknownClient) || errors.Is(err, inbox.ErrRedirect):
		refuse("invalid_client")
		return
	case err != nil:
		s.unavailable(r.Context(), w, err)
		return
	case q.Get("response_type") != "code":
		refuse("unsupported_response_type")
		return
	}
	if e := s.wrong(a); e != nil {
		refuse(e.Code)
		return
	}
	next := url.Values{}
	for _, k := range []string{"client_id", "redirect_uri", "code_challenge", "code_challenge_method", "scope", "resource", "state"} {
		if v := q.Get(k); v != "" {
			next.Set(k, v)
		}
	}
	http.Redirect(w, r, consentPath+"?"+next.Encode(), http.StatusFound)
}

// Consent is the client a person is asked about.
type Consent struct {
	Name string `json:"name" doc:"The name the client gave itself"`
	Host string `json:"host" doc:"Where it goes after the answer: a host, or this device"`
}

// ConsentAnswer is what a person decides about a client.
type ConsentAnswer struct {
	Authorization
	Allow   bool         `json:"allow" doc:"Whether to connect it"`
	Access  string       `json:"access,omitempty" enum:"read,send,manage" doc:"What it may do"`
	Inboxes []string     `json:"inboxes,omitempty" doc:"The ids of its inboxes; without it, all"`
	Limits  store.Limits `json:"limits,omitempty" doc:"What it may write without a person; without it, what the rules of each inbox allow"`
}

// ConsentResult is where the browser goes next.
type ConsentResult struct {
	RedirectTo string `json:"redirect_to" doc:"The address to open"`
}

func (s *server) consent(api huma.API) {
	add(s, api, route{"GET", "/v1/consent", "getConsent", admin, tagConsole, "Get the client that asks to connect", 200, 0, []int{400}}, func(ctx context.Context, _ inbox.Actor, r *struct {
		ClientID    string `query:"client_id" required:"true" doc:"The client"`
		RedirectURI string `query:"redirect_uri" required:"true" doc:"Its redirect URI"`
	}) (*out[Consent], error) {
		c, err := s.known(ctx, r.ClientID, r.RedirectURI)
		if err != nil {
			return nil, err
		}
		v := Consent{Name: c, Host: "this device"}
		if u, err := url.Parse(r.RedirectURI); err == nil && u.Scheme == "https" {
			v.Host = u.Host
		}
		return answer(v, nil)
	})
	add(s, api, route{"POST", "/v1/consent", "answerConsent", admin, tagConsole, "Connect a client or refuse it", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *in[ConsentAnswer]) (*out[ConsentResult], error) {
		b := r.Body
		if _, err := s.known(ctx, b.ClientID, b.RedirectURI); err != nil {
			return nil, err
		}
		if e := s.wrong(b.Authorization); e != nil {
			return answer(ConsentResult{s.back(b.Authorization, e.params())}, nil)
		}
		if !b.Allow {
			return answer(ConsentResult{s.back(b.Authorization, oauthError{"access_denied", "the person refused"}.params())}, nil)
		}
		c, err := s.Client(ctx, b.ClientID, b.RedirectURI)
		if err != nil {
			return nil, err
		}
		code, err := s.Allow(ctx, a, c, b.RedirectURI, b.Challenge, b.Access, b.Inboxes, b.Limits)
		return answer(ConsentResult{s.back(b.Authorization, url.Values{"code": {code}})}, err)
	})
}

func (s *server) known(ctx context.Context, clientID, redirect string) (string, error) {
	c, err := s.Client(ctx, clientID, redirect)
	if errors.Is(err, inbox.ErrUnknownClient) || errors.Is(err, inbox.ErrRedirect) {
		return "", &inbox.Error{Status: http.StatusBadRequest, Code: "invalid_client", Detail: err.Error()}
	}
	return c.Name, err
}

func (s *server) form(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	if !s.tokens.allow(s.client(r)) {
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusTooManyRequests, oauthError{"temporarily_unavailable", "too many requests"})
		return nil, false
	}
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, "invalid_request", "send the parameters as application/x-www-form-urlencoded")
		return nil, false
	}
	if r.PostForm.Get("client_id") == "" {
		writeOAuthError(w, "invalid_client", "client_id is required")
		return nil, false
	}
	return r.PostForm, true
}

func (s *server) token(w http.ResponseWriter, r *http.Request) {
	f, ok := s.form(w, r)
	if !ok {
		return
	}
	var (
		t   inbox.Tokens
		err error
	)
	switch f.Get("grant_type") {
	case "authorization_code":
		if f.Get("code") == "" || !verifier.MatchString(f.Get("code_verifier")) {
			writeOAuthError(w, "invalid_request", "code, redirect_uri and a code_verifier of 43 to 128 characters are required")
			return
		}
		t, err = s.Exchange(r.Context(), f.Get("code"), f.Get("client_id"), f.Get("redirect_uri"), f.Get("code_verifier"))
	case "refresh_token":
		t, err = s.Refresh(r.Context(), f.Get("refresh_token"), f.Get("client_id"))
	default:
		writeOAuthError(w, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
		return
	}
	if errors.Is(err, inbox.ErrInvalidGrant) {
		writeOAuthError(w, "invalid_grant", err.Error())
		return
	}
	if err != nil {
		s.unavailable(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": t.Access, "token_type": "Bearer", "expires_in": int(inbox.AccessLifetime.Seconds()), "refresh_token": t.Refresh, "scope": scope,
	})
}

func (s *server) revoke(w http.ResponseWriter, r *http.Request) {
	f, ok := s.form(w, r)
	if !ok {
		return
	}
	err := s.Revoke(r.Context(), f.Get("token"), f.Get("client_id"))
	if errors.Is(err, inbox.ErrInvalidGrant) {
		writeOAuthError(w, "invalid_client", "the token belongs to another client")
		return
	}
	if err != nil {
		s.unavailable(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

type registration struct {
	RedirectURIs []string `json:"redirect_uris"`
	Name         string   `json:"client_name"`
	AuthMethod   string   `json:"token_endpoint_auth_method"`
	Grants       []string `json:"grant_types"`
	Responses    []string `json:"response_types"`
}

func (m *registration) check() *oauthError {
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > maxRedirects {
		return &oauthError{"invalid_redirect_uri", "redirect_uris needs 1 to 10 URIs"}
	}
	for _, r := range m.RedirectURIs {
		if why := checkRedirect(r); why != "" {
			return &oauthError{"invalid_redirect_uri", why}
		}
	}
	m.Name = mail.Line(m.Name)
	switch {
	case m.AuthMethod != "" && m.AuthMethod != "none":
		return &oauthError{"invalid_client_metadata", "token_endpoint_auth_method must be none"}
	case len(m.Responses) > 0 && !slices.Contains(m.Responses, "code"):
		return &oauthError{"invalid_client_metadata", "response_types must hold code"}
	case len(m.Grants) > 0 && !slices.Contains(m.Grants, "authorization_code"):
		return &oauthError{"invalid_client_metadata", "grant_types must hold authorization_code"}
	case utf8.RuneCountInString(m.Name) > maxClientName:
		return &oauthError{"invalid_client_metadata", "client_name has at most 100 characters"}
	case m.Name == "":
		m.Name = "Unnamed client"
	}
	return nil
}

// checkRedirect accepts https, http on this machine (RFC 8252 section
// 7.3) and the own scheme of an app (section 7.1).
func checkRedirect(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case len(raw) > maxURILen || err != nil || !u.IsAbs():
		return "a redirect URI is absolute and has at most 2000 characters"
	case u.User != nil || strings.Contains(raw, "#"):
		return "a redirect URI has no user information and no fragment"
	case u.Scheme == "https" && u.Hostname() == "":
		return "https needs a host"
	case u.Scheme == "http" && !config.Loopback(u.Hostname()):
		return "http is only for this machine; use https"
	case !uriScheme.MatchString(u.Scheme) || slices.Contains(unsafe, u.Scheme):
		return "the scheme of a redirect URI cannot receive a code"
	}
	return ""
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	if !s.registry.allow(s.client(r)) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, oauthError{"temporarily_unavailable", "too many clients registered from this address; wait a minute"})
		return
	}
	var m registration
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		writeOAuthError(w, "invalid_client_metadata", "send the client metadata as a JSON object")
		return
	}
	if e := m.check(); e != nil {
		writeOAuthError(w, e.Code, e.Description)
		return
	}
	c, err := s.RegisterClient(r.Context(), m.Name, m.RedirectURIs)
	if err != nil {
		s.unavailable(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id": c.ID, "client_id_issued_at": s.Now().Unix(), "client_name": c.Name, "redirect_uris": c.RedirectURIs,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none", "scope": scope,
	})
}
