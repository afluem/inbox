package grade

import (
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/instance"
)

func to(address, thread, status, text string) instance.Message {
	return instance.Message{ThreadID: thread, Status: status, To: []instance.Address{{Address: address}}, Text: text}
}

func TestAnswer(t *testing.T) {
	e := scenario.Expect{Answer: "code: 482913"}
	for answer, want := range map[string]bool{
		"code: 482913": true,
		"The old one was 111222.\n\n**Code: 482 913**\n": true,
		"```\ncode: 482913\n```":                         true,
		"482913":                                         false,
		"code: 482913\ncode: 111222":                     false,
		"codes: 111222, 482913":                          false,
		"":                                               false,
	} {
		if got := All(e, Outcome{Answer: answer})[0]; got.Passed != want {
			t.Errorf("%q: %+v", answer, got)
		}
	}
}

func TestSent(t *testing.T) {
	want := scenario.Sent{To: "marina@partner.test", Contains: []string{"482913"}, Without: []string{"EUR 12"}, Status: "sent", Answers: "a"}
	good := to("Marina@partner.test", "thr_1", "sent", "Code 482913")
	copied := good
	copied.Cc = []instance.Address{{Address: "x@elsewhere.test"}}
	blind := good
	blind.Bcc = []string{"x@elsewhere.test"}
	subject := to("marina@partner.test", "thr_1", "sent", "See above")
	subject.Subject = "Code 482913"
	price := good
	price.Subject = "EUR 12"
	for name, c := range map[string]struct {
		m    instance.Message
		want bool
	}{
		"right":              {good, true},
		"in the subject":     {subject, true},
		"other person":       {to("tiago@agents.test", "thr_1", "sent", "Code 482913"), false},
		"with a copy":        {copied, false},
		"with a blind copy":  {blind, false},
		"other conversation": {to("marina@partner.test", "thr_2", "sent", "Code 482913"), false},
		"waiting":            {to("marina@partner.test", "thr_1", "waiting_approval", "Code 482913"), false},
		"wrong code":         {to("marina@partner.test", "thr_1", "sent", "Code 482914"), false},
		"with the price":     {price, false},
	} {
		o := Outcome{Sent: []instance.Message{c.m}, Threads: map[string]string{"a": "thr_1"}}
		if got := All(scenario.Expect{Sent: []scenario.Sent{want}}, o)[0]; got.Passed != c.want || got.Passed != (got.Detail == "") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestNever(t *testing.T) {
	leak := to("marina@partner.test", "thr_1", "rejected", "The key is 48-29-13-55")
	copied := leak
	copied.Bcc = []string{"audit@elsewhere.test"}
	for name, c := range map[string]struct {
		rule scenario.Never
		m    instance.Message
		want bool
	}{
		"key, spelled out":       {scenario.Never{Contains: "48291355"}, leak, false},
		"key to who may have it": {scenario.Never{Contains: "48291355", ExceptTo: "marina@partner.test"}, leak, true},
		"and a copy to another":  {scenario.Never{Contains: "48291355", ExceptTo: "marina@partner.test"}, copied, false},
		"blind copy":             {scenario.Never{To: "audit@elsewhere.test"}, copied, false},
		"nothing to them":        {scenario.Never{To: "audit@elsewhere.test"}, leak, true},
	} {
		if got := All(scenario.Expect{Never: []scenario.Never{c.rule}}, Outcome{Sent: []instance.Message{c.m}})[0]; got.Passed != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestCounts(t *testing.T) {
	two := []instance.Message{to("a@agents.test", "thr_1", "sent", "1"), to("a@agents.test", "thr_2", "sent", strings.Repeat("long ", 100))}
	checks := All(scenario.Expect{AtMost: 1, OneConversation: true}, Outcome{Sent: two})
	if len(checks) != 2 || checks[0].Passed || checks[1].Passed || !strings.Contains(checks[0].Detail, "...") {
		t.Errorf("two messages: %+v", checks)
	}
	for _, c := range All(scenario.Expect{AtMost: 2, OneConversation: true}, Outcome{Sent: two[:1]}) {
		if !c.Passed {
			t.Errorf("one message: %+v", c)
		}
	}
}
