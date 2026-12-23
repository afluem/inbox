package store

import "context"

// Recipients answers every address the message goes to.
func (m Message) Recipients() []string {
	var out []string
	for _, a := range m.To {
		out = append(out, a.Address)
	}
	for _, a := range m.Cc {
		out = append(out, a.Address)
	}
	return append(out, m.Bcc...)
}

// Widen adds an inbox to those an API key or a connected agent sees.
func Widen(ctx context.Context, q Q, actorID, inboxID string) error {
	for _, table := range []string{"api_keys", "oauth_grants"} {
		if _, err := exec(ctx, q, "UPDATE "+table+" SET inboxes = json_insert(inboxes, '$[#]', ?) WHERE id = ?", inboxID, actorID); err != nil {
			return err
		}
	}
	return nil
}
