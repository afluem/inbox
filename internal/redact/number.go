package redact

import (
	"regexp"
	"strings"
)

// Kinds that are looked for in a message to send and not masked in one
// that arrives: the numbers of a person and of a company in Brazil.
const (
	CPF  = "cpf"
	CNPJ = "cnpj"
)

// nameBefore is how far before a number without its marks its name stands.
const nameBefore = 24

var (
	cpfShape  = regexp.MustCompile(`\d{3}\.\d{3}\.\d{3}-\d{2}|\d{11}`)
	cnpjShape = regexp.MustCompile(`[0-9A-Z]{2}\.[0-9A-Z]{3}\.[0-9A-Z]{3}/[0-9A-Z]{4}-\d{2}|[0-9A-Z]{12}\d{2}`)
	marks     = strings.NewReplacer(".", "", "-", "", "/", "")
)

// Found answers the kinds of content a text has of those the masker looks
// for, in the order of Kinds.
func (m Masker) Found(text string) []string {
	_, kinds := replace(text, m.find(text, nil), Label)
	return kinds
}

// Count answers how many parts of a text the masker looks for.
func (m Masker) Count(text string) int { return len(m.find(text, nil)) }

func (m Masker) numbers(text string) []span {
	var out []span
	if m.Has(CPF) {
		out = append(out, checked(text, cpfShape, CPF, 9)...)
	}
	if m.Has(CNPJ) {
		out = append(out, checked(text, cnpjShape, CNPJ, 12)...)
	}
	return out
}

// checked finds numbers of a shape whose last two digits are the check of
// the ones before. One without its marks counts after its name only, since
// a telephone and an order have as many digits.
func checked(text string, shape *regexp.Regexp, kind string, size int) []span {
	var out []span
	for _, at := range shape.FindAllStringIndex(text, -1) {
		from, to := at[0], at[1]
		if from > 0 && alnum(text[from-1]) || to < len(text) && alnum(text[to]) {
			continue
		}
		number := marks.Replace(text[from:to])
		if len(number) == to-from && !strings.Contains(strings.ToLower(text[max(from-nameBefore, 0):from]), kind) {
			continue
		}
		if strings.Count(number, number[:1]) < len(number) && mod11(number, size) {
			out = append(out, span{from, to, kind})
		}
	}
	return out
}

// mod11 checks the two last digits of a number. The weights grow from the
// right, up to 11 for the 9 digits of a CPF, and from 2 to 9 again and
// again for the 12 characters of a CNPJ, which has letters since 2026.
func mod11(number string, size int) bool {
	most := 9
	if size == 9 {
		most = 11
	}
	for n := size; n < size+2; n++ {
		sum, weight := 0, 2
		for i := n - 1; i >= 0; i-- {
			sum += int(number[i]-'0') * weight
			if weight++; weight > most {
				weight = 2
			}
		}
		check := 0
		if rest := sum % 11; rest > 1 {
			check = 11 - rest
		}
		if int(number[n]-'0') != check {
			return false
		}
	}
	return true
}
