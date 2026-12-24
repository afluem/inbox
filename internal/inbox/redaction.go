package inbox

import (
	"context"
	"net/http"
	"slices"

	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

// previewed is how much of a text the preview of a list is made from.
const previewed = 4000

// masked reports whether the actor reads mail with the redactions of its
// inbox: every connected agent, and an API key without manage access.
func (a Actor) masked() bool {
	return a.Kind == Agent || (a.Kind == APIKey && a.Access != store.AccessManage)
}

// Masks reports whether the actor reads m with parts masked.
func (s *Service) Masks(a Actor, m store.Message) bool { return a.masked() && !m.Masks.Empty() }

// MaskText answers a text that belongs to m, such as a file of it, as the
// actor may read it.
func (s *Service) MaskText(a Actor, m store.Message, text string) string {
	if !s.Masks(a, m) {
		return text
	}
	out, _ := redact.New(m.Masks.Kinds, m.Masks.Patterns).Mask(text, unverifiedCodes(m))
	return out
}

// Original answers a message whose bytes the actor may read as they
// came, which is none that it reads masked.
func (s *Service) Original(ctx context.Context, a Actor, ref string) (store.Message, error) {
	m, err := s.Get(ctx, a, ref)
	if err == nil && s.Masks(a, m) {
		return store.Message{}, refuse(http.StatusForbidden, "redacted", "this inbox masks parts of its mail for %s, so the message as it came is for a person or an API key with manage access; read its text instead", a.Name)
	}
	return m, err
}

// unverifiedCodes answers the one-time codes of a received message whose
// sender could not be verified.
func unverifiedCodes(m store.Message) []string {
	if m.Direction != store.Inbound || m.Authentication.Result == "pass" {
		return nil
	}
	return m.Codes
}

// mask replaces in each message what its inbox masks for the actor, and
// notes in it which kinds of content that was. A message read whole gets
// an event in its history the first time each kind is masked; in a list,
// where only the start of the text is read, it gets none.
func (s *Service) mask(ctx context.Context, a Actor, whole bool, list ...*store.Message) error {
	if !a.masked() {
		return nil
	}
	var starts map[string]string
	if !whole {
		var ids []string
		for _, m := range list {
			if !m.Masks.Empty() {
				ids = append(ids, m.ID)
			}
		}
		if len(ids) > 0 {
			var err error
			if starts, err = store.StartOfText(ctx, s.DB.Read(), ids, previewed); err != nil {
				return err
			}
		}
	}
	var noted []*store.Message
	for _, m := range list {
		if m.Masks.Empty() {
			continue
		}
		masker := redact.New(m.Masks.Kinds, m.Masks.Patterns)
		codes := unverifiedCodes(*m)
		var kinds []string
		apply := func(text string) string {
			out, found := masker.Mask(text, codes)
			for _, k := range found {
				if !slices.Contains(kinds, k) {
					kinds = append(kinds, k)
				}
			}
			return out
		}
		m.Subject = apply(m.Subject)
		if whole {
			m.Text = apply(m.Text)
			m.Preview = preview(m.Text, 160)
		} else {
			m.Preview = preview(apply(starts[m.ID]), 160)
		}
		m.Links = slices.Clone(m.Links)
		for i, l := range m.Links {
			m.Links[i] = store.Link{URL: apply(l.URL), Text: apply(l.Text)}
		}
		if masker.Has(redact.Code) && len(codes) > 0 {
			m.Codes = nil
			if !slices.Contains(kinds, redact.Code) {
				kinds = append(kinds, redact.Code)
			}
		}
		order := append(slices.Clone(redact.Kinds), redact.Custom)
		slices.SortFunc(kinds, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
		m.Redacted = kinds
		if whole && slices.ContainsFunc(kinds, func(k string) bool { return !slices.Contains(m.Masked, k) }) {
			noted = append(noted, m)
		}
	}
	if len(noted) == 0 {
		return nil
	}
	return s.DB.Write(ctx, func(q store.Q) error {
		for _, m := range noted {
			for _, k := range m.Redacted {
				if !slices.Contains(m.Masked, k) {
					m.Masked = append(slices.Clone(m.Masked), k)
				}
			}
			if err := store.MarkMasked(ctx, q, m.ID, m.Masked); err != nil {
				return err
			}
			if err := s.happened(ctx, q, *m, store.KindRedacted, itself, store.Evidence{Redacted: m.Redacted, Reader: a.Name}); err != nil {
				return err
			}
		}
		return nil
	})
}
