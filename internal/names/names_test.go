package names

import (
	"slices"
	"testing"
)

func TestKeys(t *testing.T) {
	for name, want := range map[string]string{
		"João Silva": "joao silva", "Álvaro Dias": "alvaro dias", "B1a R0cha": "bla rocha", "Ana": "", "": "", "ana@example.com": "ana example com",
	} {
		if got := Key(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
	if !slices.Contains(Keys("Souza, Ana Maria"), "ana maria souza") {
		t.Errorf("a last name first: %q", Keys("Souza, Ana Maria"))
	}
}
