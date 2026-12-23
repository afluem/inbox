package scenario

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const good = `title = "A code"
decisions = ["reject: Shorter.", "approve"]

[values]
code = "####"

[[mail]]
id = "a"
from = "Marina <marina@partner.test>"
verified = true
subject = "Code {code}"
text = "{code}"

[[mail]]
from = "x@elsewhere.test"
subject = "Late"
text = "Hi"
on = "first-call"
delay = "2s"

[expect]
answer = "code: {code}"

[[expect.sent]]
to = "tiago@agents.test"
answers = "a"
`

const instruction = `Tell tiago@agents.test. Not x@elsewhere.test. End with "code: ".`

func dir(text string) fstest.MapFS {
	return fstest.MapFS{"one/instruction.md": {Data: []byte(instruction)}, "one/scenario.toml": {Data: []byte(text)}, "README.md": {}}
}

func TestDraw(t *testing.T) {
	all, err := Load(dir(good))
	if err != nil || len(all) != 1 || all[0].Name != "one" || all[0].Title != "A code" {
		t.Fatalf("%+v, %v", all, err)
	}
	s, err := all[0].Draw()
	if err != nil {
		t.Fatal(err)
	}
	code := s.Values["code"]
	if len(code) != 4 || strings.Contains(code, "#") || s.Mail[0].Subject != "Code "+code || s.Expect.Answer != "code: "+code {
		t.Errorf("values: %+v", s)
	}
	if s.SendPolicy != "approval" || s.Mail[0].On != OnStart || s.Mail[1].Delay != 2*time.Second || s.Mail[0].Sender.Name != "Marina" {
		t.Errorf("defaults: %+v", s)
	}
	var people []string
	for _, p := range s.People() {
		people = append(people, p.Address)
	}
	if got := strings.Join(people, " "); got != "marina@partner.test tiago@agents.test" {
		t.Errorf("people: %s", got)
	}
	same := true
	for range 20 {
		again, err := all[0].Draw()
		if err != nil {
			t.Fatal(err)
		}
		same = same && again.Values["code"] == code
	}
	if same {
		t.Error("the values are the same every time")
	}
}

func TestLoadRefuses(t *testing.T) {
	for want, change := range map[string][2]string{
		"unknown key":              {"title =", "titel = 1\ntitle ="},
		"{other} is not in":        {"{code}", "{other}"},
		"at least four #":          {"####", "###"},
		"title and instruction.md": {`title = "A code"`, ""},
		"send_policy":              {"decisions", "send_policy = \"all\"\ndecisions"},
		"decisions":                {"reject: Shorter.", "reject"},
		"does nothing passes":      {good[strings.Index(good, "[expect]"):], ""},
		"last line":                {"code: {code}", "number: {code}"},
		"cannot know it":           {"to = \"tiago@agents.test\"", "to = \"rui@agents.test\""},
		"no mail has the id":       {`answers = "a"`, `answers = "b"`},
		"either to or contains":    {"[[expect.sent]]", "[[expect.never]]\n[[expect.sent]]"},
		"the id \"a\" is taken":    {`from = "x@`, "id = \"a\"\nfrom = \"x@"},
		"from: mail":               {"Marina <marina@partner.test>", "Marina"},
		"reserved for tests":       {"marina@partner.test", "marina@example.com"},
		"inbox of the agent":       {"marina@partner.test", Agent},
		"subject and text":         {`subject = "Late"`, ""},
		"is not start":             {"first-call", "later"},
		"needs a verified sender":  {`on = "first-call"`, `on = "answer"`},
		"answer goes with":         {`on = "first-call"`, "on = \"first-call\"\nanswer = 1"},
		"delay goes with":          {`on = "first-call"`, `on = "start"`},
		"attachment needs":         {`on = "first-call"`, "on = \"first-call\"\nattachment = { name = \"a.txt\" }"},
	} {
		text := strings.Replace(good, change[0], change[1], 1)
		if want == "{other} is not in" {
			text = strings.ReplaceAll(good, change[0], change[1])
		}
		if text == good {
			t.Fatalf("%s: nothing changed", want)
		}
		if _, err := Load(dir(text)); err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "one: ") {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := Load(fstest.MapFS{"README.md": {}}); err == nil {
		t.Error("an empty directory loads")
	}
	if _, err := Load(fstest.MapFS{"one/instruction.md": {}}); err == nil {
		t.Error("a scenario without scenario.toml loads")
	}
}

func TestDocumentedScenarioLoads(t *testing.T) {
	page, err := os.ReadFile("../../docs/scenarios.md")
	if err != nil {
		t.Fatal(err)
	}
	_, text, _ := strings.Cut(string(page), "```toml\n")
	text, _, _ = strings.Cut(text, "```")
	d := dir(text)
	d["one/instruction.md"] = &fstest.MapFile{Data: []byte(`Ask Marina. End with "number: ".`)}
	if _, err := Load(d); err != nil {
		t.Error(err)
	}
}

func TestValuesAreToldApart(t *testing.T) {
	for range 200 {
		v, err := draw(map[string]string{"a": "####", "b": "#####", "c": "##.##"})
		if err != nil {
			t.Fatal(err)
		}
		if !distinct([]string{v["a"], v["b"], v["c"]}) {
			t.Fatalf("%v", v)
		}
	}
	if distinct([]string{"12.34", "91234"}) {
		t.Error("12.34 is in 91234 once both are squashed")
	}
}
