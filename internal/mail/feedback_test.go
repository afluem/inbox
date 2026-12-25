package mail

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFeedback(t *testing.T) {
	report := func(fields, about string) string {
		return "From: fbl@provider.example\r\nContent-Type: multipart/report; report-type=feedback-report; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nA complaint.\r\n" +
			"--b\r\nContent-Type: message/feedback-report\r\n\r\n" + fields + "\r\n\r\n--b\r\nContent-Type: " + about + "\r\n\r\nFrom: agent@inbox.example\r\nMessage-ID: <msg_1@inbox.example>\r\nSubject: Hello\r\n\r\nHi\r\n--b--\r\n"
	}
	const fields = "Feedback-Type: abuse\r\nUser-Agent: Provider/1\r\nVersion: 1"
	for name, tc := range map[string]struct {
		raw  string
		want *Feedback
	}{
		"with a recipient":     {report(fields+"\r\nOriginal-Rcpt-To: <ana@partner.example>", "message/rfc822"), &Feedback{"abuse", "Provider/1", []string{"ana@partner.example"}, "msg_1@inbox.example"}},
		"without one":          {report(fields, "text/rfc822-headers"), &Feedback{"abuse", "Provider/1", nil, "msg_1@inbox.example"}},
		"in capitals":          {report("Feedback-Type: Abuse\r\nUser-Agent: Provider/1", "Message/RFC822"), &Feedback{"abuse", "Provider/1", nil, "msg_1@inbox.example"}},
		"no type":              {report("Version: 1", "message/rfc822"), nil},
		"no message":           {report(fields, "text/plain"), nil},
		"a letter":             {"From: ana@partner.example\r\n\r\nFeedback-Type: abuse\r\n", nil},
		"no parts":             {"From: ana@partner.example\r\nContent-Type: multipart/report\r\n\r\nHi\r\n", nil},
		"cut in the middle":    {report(fields, "message/rfc822")[:260], nil},
		"nothing":              {"", nil},
		"more parts than read": {"From: a@b.example\r\nContent-Type: multipart/report; boundary=b\r\n\r\n" + strings.Repeat("--b\r\n\r\nx\r\n", 5000) + "--b--\r\n", nil},
	} {
		if got := ParseFeedback(strings.NewReader(tc.raw)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}
