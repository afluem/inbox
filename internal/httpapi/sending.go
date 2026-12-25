package httpapi

import (
	"context"
	"net"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

const (
	sendsNothing = "off"
	sendsByRelay = "relay"
	sendsDirect  = "direct"
)

// Sending is how mail leaves the instance.
type Sending struct {
	Mode        string       `json:"mode" enum:"off,relay,direct" doc:"off: mail stays in the instance. relay: an SMTP server sends it. direct: the instance delivers it to the servers of the recipients"`
	Service     string       `json:"service,omitempty" doc:"What runs the relay, as the person who set it chose"`
	Host        string       `json:"host,omitempty" doc:"The name of the relay"`
	Port        int          `json:"port,omitempty" doc:"The port of the relay"`
	Security    string       `json:"security,omitempty" enum:"starttls,tls,none" doc:"How the connection to the relay is encrypted"`
	Username    string       `json:"username,omitempty" doc:"The user name at the relay"`
	HasPassword bool         `json:"has_password" doc:"A password is stored, encrypted. Nothing shows it again"`
	Fixed       bool         `json:"fixed" doc:"INBOX_RELAY_URL sets this, so it does not change here"`
	Problem     string       `json:"problem,omitempty" doc:"Why the stored settings are not in use"`
	Test        *SendingTest `json:"test,omitempty" doc:"The last test since the instance started"`
}

// SendingTest is a message sent to see whether mail leaves the instance.
type SendingTest struct {
	To             string                `json:"to" doc:"Where it went"`
	Returns        bool                  `json:"returns" doc:"It goes to the instance itself, by way of the internet"`
	Reply          string                `json:"reply,omitempty" doc:"What the server that took it answered"`
	SentAt         time.Time             `json:"sent_at" doc:"When it was sent"`
	ArrivedAt      *time.Time            `json:"arrived_at,omitempty" doc:"When it came back"`
	Authentication *store.Authentication `json:"authentication,omitempty" doc:"What a receiver can verify about mail of the domain, once it came back"`
	Warning        string                `json:"warning,omitempty" doc:"What to change when the message came back without a DKIM signature of its domain"`
}

func sendingView(v inbox.Sending) Sending {
	out := Sending{Mode: sendsNothing, Service: v.Service, Fixed: v.Fixed, Problem: v.Problem}
	if r := v.Relay; r != nil {
		out.Mode = sendsDirect
		if !r.Direct {
			_, port, _ := net.SplitHostPort(r.Addr)
			out.Mode, out.Host, out.Security, out.Username, out.HasPassword = sendsByRelay, r.Host, r.Security(), r.Username, r.Password != ""
			out.Port, _ = strconv.Atoi(port)
			if out.HasPassword && r.Username == r.Password {
				out.Username = ""
			}
		}
	}
	if v.Test != nil {
		out.Test = new(testView(*v.Test))
	}
	return out
}

func testView(t inbox.SendingTest) SendingTest {
	v := SendingTest{To: t.To, Returns: t.Returns, Reply: t.Reply, SentAt: t.SentAt}
	if !t.ArrivedAt.IsZero() {
		v.ArrivedAt, v.Authentication, v.Warning = &t.ArrivedAt, &t.Authentication, t.Warning
	}
	return v
}

// NewSending is how mail should leave the instance.
type NewSending struct {
	Mode     string  `json:"mode" enum:"relay,direct" doc:"relay needs a host. direct needs port 25 to be open towards other servers"`
	Service  string  `json:"service,omitempty" maxLength:"40" example:"ses" doc:"A name for what runs the relay"`
	Host     string  `json:"host,omitempty" maxLength:"253" example:"email-smtp.us-east-1.amazonaws.com" doc:"The name of the relay"`
	Port     int     `json:"port,omitempty" minimum:"1" maximum:"65535" default:"587" doc:"The port of the relay"`
	Security string  `json:"security,omitempty" enum:"starttls,tls,none" default:"starttls" doc:"starttls is usual on 587 and tls on 465. none is for a server on a private network, without a password"`
	Username string  `json:"username,omitempty" maxLength:"500" doc:"The user name at the relay"`
	Password *string `json:"password,omitempty" maxLength:"2000" doc:"The password at the relay. Without this field the stored one stays, for the same host and user name"`
}

// NewSendingTest is a test to send.
type NewSendingTest struct {
	Domain string `json:"domain,omitempty" example:"agents.example.com" doc:"The domain it is from; without it, the hostname of the instance"`
	To     string `json:"to,omitempty" example:"ana@example.com" doc:"Where it goes; without it, back to the instance, which then knows whether it arrived"`
}

func (s *server) sending(api huma.API) {
	add(s, api, route{"GET", "/v1/sending", "getSending", admin, tagConsole, "Get how mail leaves the instance", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[Sending], error) {
		v, err := s.Sending(ctx, a)
		return answer(sendingView(v), err)
	})
	add(s, api, route{"PUT", "/v1/sending", "setSending", admin, tagConsole, "Check a way to send mail and use it", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *in[NewSending]) (*out[Sending], error) {
		b := r.Body
		v, err := s.SetSending(ctx, a, inbox.NewSending{
			Service: b.Service, Direct: b.Mode == sendsDirect, Host: b.Host, Port: b.Port, Security: b.Security, Username: b.Username, Password: b.Password,
		})
		return answer(sendingView(v), err)
	})
	add(s, api, route{"DELETE", "/v1/sending", "stopSending", admin, tagConsole, "Keep mail in the instance", 204, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*nothing, error) {
		return nil, s.StopSending(ctx, a)
	})
	add(s, api, route{"POST", "/v1/sending/test", "testSending", admin, tagConsole, "Send a test message", 200, 0, []int{404, 409}}, func(ctx context.Context, a inbox.Actor, r *in[NewSendingTest]) (*out[SendingTest], error) {
		t, err := s.TestSending(ctx, a, r.Body.Domain, r.Body.To)
		return answer(testView(t), err)
	})
}
