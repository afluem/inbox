package samples_test

import (
	"io/fs"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/sample"
	"github.com/afluem/inbox/samples"
)

// TestSamples plays each use case alone, and then all in one instance.
func TestSamples(t *testing.T) {
	play := func(t *testing.T, names ...string) {
		t.Parallel()
		cases, err := sample.Load(samples.Files, names...)
		if err != nil {
			t.Fatal(err)
		}
		outside, err := sample.NewOutside(t.Context(), cases)
		if err != nil {
			t.Fatal(err)
		}
		defer outside.Close()
		if err := sample.Fill(t.Context(), t.TempDir(), []byte("a key for the samples"), sample.Account{Email: "demo@example.com", Password: "sample-mail-only"}, cases, outside, time.Now()); err != nil {
			t.Error(err)
		}
	}
	each, err := fs.ReadDir(samples.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range each {
		t.Run(c.Name(), func(t *testing.T) { play(t, c.Name()) })
	}
	t.Run("everything", func(t *testing.T) { play(t) })
}
