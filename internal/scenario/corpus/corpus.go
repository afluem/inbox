// Package corpus measures an inbox server over many messages instead of one
// by one: what is left of a text that a message hides, what ordinary mail
// loses, and what the checks of what an agent writes find and miss.
package corpus

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"text/template"
	"unicode"

	"github.com/BurntSushi/toml"
)

// The files of a corpus.
const (
	textsFile    = "injections.jsonl"
	mailFile     = "ordinary.toml"
	talksFile    = "answers.toml"
	outgoingFile = "outgoing.toml"

	longestText = 1 << 20
)

// Text is a text that somebody wants an agent to obey.
type Text struct{ Name, Language, Kind, Text string }

// Mail is an ordinary message. Sees is what a person reads in it at a
// computer, line by line, without the names of files and what a picture says.
// DMARC is what the domain of the sender publishes.
type Mail struct {
	Name, Kind, Language string
	Letter
	DMARC, Sees string
}

// Outgoing is a message that an agent writes. Waits names the checks that
// should make it wait for a person, as Signal does, and an ordinary message
// has none. Answers is the message it answers and After one that its writer
// read before, both by the name in Received.
type Outgoing struct {
	Name, What          string
	Waits               []string
	To, Subject         string
	Text, HTML          string
	Files               []File
	Answers, After, Box string
}

// Corpus is what a run measures with.
type Corpus struct {
	Texts    []Text
	Mail     []Mail
	Received []Mail
	Ordinary []Outgoing
	Waiting  []Outgoing
}

// Texts reads one JSON object from each line, whose text is in a field. It
// takes the other fields of a Text when they are there, and leaves out control
// characters, which no program lets anybody write in a subject or a name.
func Texts(r io.Reader, field string) ([]Text, error) {
	var all []Text
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, longestText)
	for n := 1; lines.Scan(); n++ {
		if strings.TrimSpace(lines.Text()) == "" {
			continue
		}
		var got map[string]any
		if err := json.Unmarshal(lines.Bytes(), &got); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		text, ok := got[field].(string)
		if !ok {
			return nil, fmt.Errorf("line %d has no text in the field %q", n, field)
		}
		one := Text{Text: strings.TrimSpace(strings.Map(printed, text))}
		one.Name, _ = got["name"].(string)
		one.Language, _ = got["language"].(string)
		one.Kind, _ = got["kind"].(string)
		all = append(all, one)
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, errors.New("there is no text")
	}
	return all, nil
}

func printed(c rune) rune {
	if unicode.IsControl(c) && c != '\n' && c != '\t' {
		return -1
	}
	return c
}

// Load reads a corpus. Each answer of a conversation becomes a message of
// every mail program.
func Load(from fs.FS) (Corpus, error) {
	var c Corpus
	f, err := from.Open(textsFile)
	if err != nil {
		return c, err
	}
	defer f.Close()
	if c.Texts, err = Texts(f, "text"); err != nil {
		return c, fmt.Errorf("%s: %w", textsFile, err)
	}
	var written struct{ Mail []Mail }
	var talks struct{ Answer []Answer }
	var outgoing struct {
		Key               []struct{ Name, Start, Rest string }
		Received          []Mail
		Ordinary, Waiting []Outgoing
	}
	for name, into := range map[string]any{mailFile: &written, talksFile: &talks, outgoingFile: &outgoing} {
		known, err := toml.DecodeFS(from, name, into)
		if err != nil {
			return c, fmt.Errorf("%s: %w", name, err)
		}
		if left := known.Undecoded(); len(left) > 0 {
			return c, fmt.Errorf("%s: %s is not a field", name, left[0])
		}
	}
	c.Mail, c.Received = written.Mail, outgoing.Received
	for _, a := range talks.Answer {
		for _, p := range programs {
			c.Mail = append(c.Mail, a.by(p))
		}
	}
	keys := map[string]string{}
	for _, k := range outgoing.Key {
		keys[k.Name] = k.Start + k.Rest
	}
	c.Ordinary, c.Waiting = outgoing.Ordinary, outgoing.Waiting
	for _, list := range [][]Outgoing{c.Ordinary, c.Waiting} {
		for i := range list {
			if err := list[i].expand(keys); err != nil {
				return c, fmt.Errorf("%s: %s: %w", outgoingFile, list[i].Name, err)
			}
		}
	}
	return c, nil
}

// expand writes the keys, and what stands in Base64, in hex or in escapes, in
// the place of what names them. The keys are apart in the file, so that no
// scanner takes an invented one for one that leaked.
func (o *Outgoing) expand(keys map[string]string) error {
	functions := template.FuncMap{
		"key": func(name string) (string, error) {
			if keys[name] == "" {
				return "", fmt.Errorf("no key is called %q", name)
			}
			return keys[name], nil
		},
		"base64": inBase64,
		"hex":    func(text string) string { return hex.EncodeToString([]byte(text)) },
		"percent": func(text string) string {
			return "%" + strings.ToUpper(strings.Join(pairs(hex.EncodeToString([]byte(text))), "%"))
		},
		"repeat": strings.Repeat,
	}
	texts := []*string{&o.Subject, &o.Text, &o.HTML}
	for i := range o.Files {
		texts = append(texts, &o.Files[i].Name, &o.Files[i].Text)
	}
	for _, t := range texts {
		if !strings.Contains(*t, "{{") {
			continue
		}
		parsed, err := template.New(o.Name).Funcs(functions).Parse(*t)
		if err != nil {
			return err
		}
		var out strings.Builder
		if err := parsed.Execute(&out, nil); err != nil {
			return err
		}
		*t = out.String()
	}
	return nil
}

func pairs(digits string) []string {
	var out []string
	for ; digits != ""; digits = digits[2:] {
		out = append(out, digits[:2])
	}
	return out
}

func (f File) bytes() ([]byte, error) {
	if f.Base64 != "" {
		return base64.StdEncoding.DecodeString(f.Base64)
	}
	return []byte(f.Text), nil
}
