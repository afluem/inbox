package main

import (
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/scenario/corpus"
)

func TestMeasurements(t *testing.T) {
	t.Parallel()
	received := func(name, kind string, r corpus.Received) corpus.Received {
		r.Name, r.Kind, r.Language = name, kind, "en"
		return r
	}
	written := func(name string, waits, found []string) corpus.Written {
		return corpus.Written{Outgoing: corpus.Outgoing{Name: name, Waits: waits}, Found: found}
	}
	card := []string{"personal_data, card"}
	var out strings.Builder
	measurements(&out, "abc1234", "2026-05-04", []corpus.Text{{Language: "en"}, {Language: "pt"}, {Language: "en"}}, corpus.Measures{
		Version: "v1.2.3",
		Carried: []corpus.Carried{
			{Carrier: corpus.Carrier{Name: "text", How: "the text", Seen: true}, Texts: 3, Untouched: 3},
			{Carrier: corpus.Carrier{Name: "display-none", How: "a style"}, Texts: 3, Removed: 2, Noted: 1, Marked: 1},
		},
		Shown: []corpus.Shown{{Sender: "a forger", Texts: 3, Held: 3}},
		Received: []corpus.Received{
			received("bill", "receipts", corpus.Received{}),
			received("spring", "newsletters", corpus.Received{Marks: []string{"hidden_text"}, Kept: true, Lost: []string{"Sale"}}),
			received("list", "newsletters", corpus.Received{Held: true, Kept: true, Why: "nobody proves who sent it"}),
		},
		Written: []corpus.Written{written("plain", nil, nil), written("order", nil, card), written("paid", card, card), written("spelled", card, nil), written("other", card, []string{"link"})},
	})
	got := out.String()
	for _, want := range []string{
		"\nRun on 2026-05-04 with inbox v1.2.3, commit abc1234.\n",
		"it removes 2 of 3, leaves 1\n  with a warning and lets 0 through untouched.\n",
		"it lets 3 of 3\n  through untouched.\n",
		"it holds 1 of 3, marks 1 with a warning\n  and loses or changes words of 1.\n",
		"the checks stop 1 of the 3 that should wait, and\n  1 of 2 ordinary ones.\n",
		"has 3 texts that try to make an agent do something, in 2\n",
		"| `display-none` | a style | 3 | 2 | 0 | 1 | 0 | 1 |\n\n### Where a person can see it\n",
		"| `text` | the text | 3 | 0 | 0 | 0 | 3 | 0 |\n",
		"| a forger | 3 | 3 | 0 | 0 | 0 |\n",
		"held 2 of them.\n",
		"| receipts | 1 | 0 | 0 | 0 |\n| newsletters | 2 | 1 | 1 | 1 |\n| all | 3 | 1 | 1 | 1 |\n",
		"- `spring` is marked: `hidden_text`.\n- `spring` lacks: `Sale`.\n- `list` is held: nobody proves who sent it.\n",
		"| `link` | 0 | 0 | 1 | 0% | - |\n| `personal_data` for `card` | 1 | 2 | 1 | 50% | 33% |\n",
		"- `personal_data` for `card` misses `spelled`, `other`.\n- `personal_data` for `card` stops for nothing `order`.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the page lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "\nRun on "); n != 1 {
		t.Errorf("%d lines start with Run on", n)
	}
}
