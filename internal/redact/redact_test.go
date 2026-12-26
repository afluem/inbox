package redact

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMask(t *testing.T) {
	every := New(Kinds, []string{"Project Falcon", "ACC-*", "*@corp.example", "inv*2026*x", "acord\u00e3o"})
	for _, tc := range []struct {
		name, text, want string
		codes            []string
		kinds            []string
	}{
		{"nothing", "Order 4902 leaves on 2026-12-23 at 14:30, for 129.90 euros.", "Order 4902 leaves on 2026-12-23 at 14:30, for 129.90 euros.", nil, nil},
		{"card with spaces", "Pay with 4111 1111 1111 1111 please.", "Pay with [card number removed] please.", nil, []string{Card}},
		{"card with hyphens", "4111-1111-1111-1111", "[card number removed]", nil, []string{Card}},
		{"card in one piece", "card:5500005555555559.", "card:[card number removed].", nil, []string{Card}},
		{"card before a year", "4111 1111 1111 1111 12 2028", "[card number removed] 12 2028", nil, []string{Card}},
		{"fails the Luhn check", "4111 1111 1111 1112", "4111 1111 1111 1112", nil, nil},
		{"digits of a longer name", "ref A4111111111111111 and 4111111111111111b", "ref A4111111111111111 and 4111111111111111b", nil, nil},
		{"in a table", "card,4111111111111111,x and 1,4111111111111111", "card,[card number removed],x and 1,4111111111111111", nil, []string{Card}},
		{"in a row after a number", "Ana,12,4111111111111111\nLiv,7,4111111111111111,x", "Ana,12,[card number removed]\nLiv,7,[card number removed],x", nil, []string{Card}},
		{"card in Arabic digits", "\u0664\u0661\u0661\u0661 \u0661\u0661\u0661\u0661 \u0661\u0661\u0661\u0661 \u0661\u0661\u0661\u0661", "[card number removed]", nil, []string{Card}},
		{"card in digits for mathematics", "\U0001d7d2\U0001d7cf\U0001d7cf\U0001d7cf111111111111", "[card number removed]", nil, []string{Card}},
		{"zeros", "0000 0000 0000 0000", "0000 0000 0000 0000", nil, nil},
		{"iban in groups", "IBAN DE89 3704 0044 0532 0130 00 Thanks", "IBAN [IBAN removed] Thanks", nil, []string{IBAN}},
		{"iban in one piece", "to GB82WEST12345698765432, today", "to [IBAN removed], today", nil, []string{IBAN}},
		{"wrong iban", "FR14 2004 1010 0505 0001 3M02 607", "FR14 2004 1010 0505 0001 3M02 607", nil, nil},
		{"iban in lower case", "file de89370400440532013000.pdf", "file [IBAN removed].pdf", nil, []string{IBAN}},
		{"card after a line break", "Charge 4111 1111\n> 1111 1111 now", "Charge [card number removed] now", nil, []string{Card}},
		{"card in a column", "4111\n1111\n1111\n1111", "4111\n1111\n1111\n1111", nil, nil},
		{"card beside other digits", "Visa2 4111 1111 1111 1111 3rd", "Visa2 [card number removed] 3rd", nil, []string{Card}},
		{"card in Japanese", "\u756a\u53f7\u306f4111111111111111\u3067\u3059", "\u756a\u53f7\u306f[card number removed]\u3067\u3059", nil, []string{Card}},
		{"card with other spaces and hyphens", "4111\u00a01111\u20111111\u00a01111", "[card number removed]", nil, []string{Card}},
		{"card with characters nobody sees", "4111\u200b1111\u200b1111\u200b1111", "[card number removed]", nil, []string{Card}},
		{"card in the name of a file", "statement_4111_1111_1111_1111.pdf", "statement_[card number removed].pdf", nil, []string{Card}},
		{"card in an address", "https://example.com/?c=4111%201111%201111%201111&x=1", "https://example.com/?c=[card number removed]&x=1", nil, []string{Card}},
		{"a decimal number", "0.4111111111111111", "0.4111111111111111", nil, nil},
		{"phone with dots", "555.123.4567, +1.555.123.4567", "[phone number removed], [phone number removed]", nil, []string{Phone}},
		{"phone after a price and before a word", "3.50 0171 2345678 2nd", "3.50 [phone number removed] 2nd", nil, []string{Phone}},
		{"a sum with a plus", "+1234567.89", "+1234567.89", nil, nil},
		{"code beside Japanese", "\u30b3\u30fc\u30c9\u306f482913\u3067\u3059", "\u30b3\u30fc\u30c9\u306f[code removed]\u3067\u3059", []string{"482913"}, []string{Code}},
		{"word in the name of a file", "Project_Falcon-plan.pdf and project%20falcon", "[text removed]-plan.pdf and [text removed]", nil, []string{Custom}},
		{"word across a quoted line", "> about Project\r\n> Falcon.", "> about [text removed].", nil, []string{Custom}},
		{"word with accents", "O ACORD\u00c3O e o acord\u00e3o", "O [text removed] e o [text removed]", nil, []string{Custom}},
		{"word in JSON", "{\"name\": \"Acord\\u00e3o\"}", "{\"name\": \"[text removed]\"}", nil, []string{Custom}},
		{"word in XML", "<b>Project&#32;Falcon</b>", "<b>[text removed]</b>", nil, []string{Custom}},
		{"two that overlap", "Project Falcon ACC-4111 1111 1111 1111 1", "[text removed] [text removed] 1", nil, []string{Custom}},
		{"phone with a plus", "Call +49 30 1234567 now", "Call [phone number removed] now", nil, []string{Phone}},
		{"phone with an area code", "Tel (11) 98765-4321.", "Tel [phone number removed].", nil, []string{Phone}},
		{"phone with a country and an area code", "Tel +55 (11) 98765-4321.", "Tel [phone number removed].", nil, []string{Phone}},
		{"phone with 13 digits that pass the Luhn check", "Tel +55 11 95555-0114, +5511955550114", "Tel [phone number removed], [phone number removed]", nil, []string{Phone}},
		{"national phone", "0171 2345678 or 555-123-4567", "[phone number removed] or [phone number removed]", nil, []string{Phone}},
		{"a date and a price", "2026-12-23 10 25 and 1 000 000", "2026-12-23 10 25 and 1 000 000", nil, nil},
		{"code", "Your code is 482913. Order 482913x stays.", "Your code is [code removed]. Order 482913x stays.", []string{"482913"}, []string{Code}},
		{"code in halves", "Use 482-913 or 482 913", "Use [code removed] or [code removed]", []string{"482913"}, []string{Code}},
		{"word", "About project falcon and PROJECT FALCON.", "About [text removed] and [text removed].", nil, []string{Custom}},
		{"wildcard at the end", "Account ACC-99812-X, not ACC", "Account [text removed] not ACC", nil, []string{Custom}},
		{"wildcard at the start", "Write to ana.lima@corp.example today", "Write to [text removed] today", nil, []string{Custom}},
		{"wildcard inside", "see INV-2026-00x and inv 2026 x", "see [text removed] and inv 2026 x", nil, []string{Custom}},
		{"several kinds", "ACC-1 paid 4111 1111 1111 1111 from DE89370400440532013000, call +351 912 345 678", "[text removed] paid [card number removed] from [IBAN removed], call [phone number removed]", nil, []string{Card, IBAN, Phone, Custom}},
		{"a label is not matched again", "4111 1111 1111 1111", "[card number removed]", nil, []string{Card}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, kinds := every.Mask(tc.text, tc.codes)
			if got != tc.want || !slices.Equal(kinds, tc.kinds) {
				t.Errorf("got %q %v, want %q %v", got, kinds, tc.want, tc.kinds)
			}
		})
	}
}

func TestMaskOnlyWhatIsOn(t *testing.T) {
	text := "4111 1111 1111 1111, +49 30 1234567, code 482913"
	if got, kinds := New(nil, nil).Mask(text, []string{"482913"}); got != text || kinds != nil {
		t.Errorf("a masker without kinds changed the text: %q %v", got, kinds)
	}
	if got, _ := New([]string{Phone}, nil).Mask(text, []string{"482913"}); got != "4111 1111 1111 1111, [phone number removed], code 482913" {
		t.Errorf("only phones: %q", got)
	}
	if got, _ := New([]string{Card}, []string{"card"}).Mask("card 4111 1111 1111 1111", nil); got != "[text removed] [card number removed]" {
		t.Errorf("a pattern matched inside a label: %q", got)
	}
}

func TestBlank(t *testing.T) {
	m := New([]string{Card, Code}, []string{"Project Falcon"})
	for text, want := range map[string]string{
		"pay 4111 1111 1111 1111 now":      "pay   now",
		"4111111111111111":                 " ",
		"code 482913 for Project Falcon.":  "code   for  .",
		"nothing to leave out":             "nothing to leave out",
		"card=4111%201111%201111%201111&x": "card= &x",
	} {
		if got := m.Blank(text, []string{"482913"}); got != want {
			t.Errorf("Blank(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestQuoted(t *testing.T) {
	codes := []string{"482913", "AB12CD", "739164"}
	for text, want := range map[string][]string{
		"you sent 482913 and AB12CD": {"482913", "AB12CD"},
		"> your code is 482 913":     {"482913"},
		"14829130":                   nil,
		"":                           nil,
	} {
		if got := Quoted(text, codes); !slices.Equal(got, want) {
			t.Errorf("Quoted(%q) = %v, want %v", text, got, want)
		}
	}
	if got := Quoted("482913", nil); got != nil {
		t.Errorf("without codes it finds %v", got)
	}
}

func TestSure(t *testing.T) {
	long := strings.Repeat("word ", 400)
	if got := Sure(long + "4111 1111"); !strings.HasPrefix(long, got) || len(got) < 1000 || strings.HasSuffix(got, "wor") {
		t.Errorf("of %d bytes it keeps %d, up to %q", len(long), len(got), got[max(len(got)-10, 0):])
	}
	if got := Sure("short 4111"); got != "" {
		t.Errorf("a short text that goes on keeps %q", got)
	}
}

func TestPattern(t *testing.T) {
	for in, want := range map[string]string{"  Project   Falcon ": "Project Falcon", "ACC-**": "ACC-*", "*@corp.example": "*@corp.example"} {
		if got, err := Pattern(in); err != nil || got != want {
			t.Errorf("Pattern(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ab", "*", "a*b", "a*b*c*d*e*f", strings.Repeat("a", 101)} {
		if _, err := Pattern(in); err == nil {
			t.Errorf("Pattern(%q) is accepted", in)
		}
	}
}

func TestMaskIsLinear(t *testing.T) {
	patterns := []string{"aaa*aab", "*aaa*", "a a*b", "ab*ab*ab*ab*x"}
	for range MaxPatterns - len(patterns) {
		patterns = append(patterns, "aaaa*aaaa*b")
	}
	m := New(Kinds, patterns)
	codes := []string{"111111", "1111", "AAAA11", "121212", "11111111"}
	hard := map[string]string{
		"letters":   "a",
		"words":     "aaa aab a a ",
		"digits":    "1",
		"groups":    "1 1-1 ",
		"cards":     "4111 1111 1111 1111 ",
		"ibans":     "DE89 3704 0044 0532 0130 0",
		"capitals":  "AB12",
		"phones":    "+1 (1) 1-1 0",
		"patterns":  "abab",
		"separated": "aaa ",
		"escapes":   "%20a&#49;",
		"quotes":    "\n> > 1 ",
		"percents":  "%",
	}
	timeOf := func(text string) time.Duration {
		best := time.Hour
		for range 3 {
			start := time.Now()
			m.Mask(text, codes)
			best = min(best, time.Since(start))
		}
		return best
	}
	for name, unit := range hard {
		small, large := strings.Repeat(unit, (1<<16)/len(unit)), strings.Repeat(unit, (1<<20)/len(unit))
		a, b := timeOf(small), timeOf(large)
		if b > 20*time.Second || (b > 200*time.Millisecond && b > 64*a) {
			t.Errorf("%s: 64 KB take %s and 1 MB %s, which grows faster than the text", name, a, b)
		}
	}
}
