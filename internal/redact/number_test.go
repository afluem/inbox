package redact

import (
	"slices"
	"testing"
)

func TestFound(t *testing.T) {
	m := New([]string{Card, IBAN, CPF, CNPJ}, []string{"Project Kestrel"})
	for text, want := range map[string][]string{
		"CPF 529.982.247-25":                  {CPF},
		"529.982.247-25 is hers":              {CPF},
		"cpf: 52998224725":                    {CPF},
		"order 52998224725":                   nil,
		"529.982.247-26":                      nil,
		"111.111.111-11":                      nil,
		"CNPJ 11.222.333/0001-81":             {CNPJ},
		"CNPJ 12.ABC.345/01DE-35":             {CNPJ},
		"CNPJ 11.222.333/0001-82":             nil,
		"11222333000181":                      nil,
		"card 4111 1111 1111 1111":            {Card},
		"card 4111%201111%201111%201111":      {Card},
		"IBAN DE89 3704 0044 0532 0130 00":    {IBAN},
		"about project-kestrel":               {Custom},
		"Order 4111111111111112, 555-0100":    nil,
		"tracking 1Z999AA10123456784, 20418.": nil,
	} {
		if got := m.Found(text); !slices.Equal(got, want) {
			t.Errorf("Found(%q) = %q, want %q", text, got, want)
		}
	}
}
