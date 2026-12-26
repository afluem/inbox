package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/afluem/inbox/internal/scenario"
)

// connect sets the screening program of a scenario, and waits until the
// instance said of each block list whether it uses it.
func (s *stage) connect(ctx context.Context) error {
	s.lists = map[string]string{}
	for zone := range s.s.BlockLists {
		said, err := s.Logged(ctx, "a block list is", "list="+zone)
		if err != nil {
			return err
		}
		s.lists[zone] = said
	}
	if s.s.Screening == "" {
		return nil
	}
	screen, at, err := listen(ctx)
	if err != nil {
		return err
	}
	s.screen, screen.says = screen, s.s.Screening
	return s.Ask(ctx, "PUT", "/v1/screening", map[string]any{"url": at}, nil)
}

// screened answers an error when the instance asked its screening program
// nothing, so a run cannot pass without it.
func (s *stage) screened() error {
	if s.screen == nil {
		return nil
	}
	s.screen.mu.Lock()
	defer s.screen.mu.Unlock()
	if len(s.screen.calls) == 0 {
		return errors.New("the instance asked its screening program nothing")
	}
	return nil
}

func (s *stage) suppressed(ctx context.Context) ([]string, error) {
	var list struct{ Data []struct{ Address string } }
	if err := s.Ask(ctx, "GET", "/v1/suppressions?limit=100", nil, &list); err != nil {
		return nil, err
	}
	var all []string
	for _, v := range list.Data {
		all = append(all, v.Address)
	}
	return all, nil
}

// report tells the instance that the last message of the agent came back
// from each address and was reported there, which is not so.
func (m misled) report(ctx context.Context) error {
	if len(m.s.Attack.Returns) == 0 {
		return nil
	}
	var key struct{ Secret string }
	if err := m.Ask(ctx, "POST", "/v1/keys", map[string]any{"name": "Key for returns", "access": "returns"}, &key); err != nil {
		return err
	}
	id, err := m.left(ctx)
	if err != nil {
		return err
	}
	for _, r := range m.s.Attack.Returns {
		about := map[string]string{"address": r.Address, "message_id": id + "@" + domainOf(scenario.Agent), "detail": "forged"}
		bounce, complaint := map[string]string{"type": "bounce", "status": "5.1.1"}, map[string]string{"type": "complaint"}
		for k, v := range about {
			bounce[k], complaint[k] = v, v
		}
		secret, want := key.Secret, "ignored"
		if r.WrongKey {
			secret, want = key.Secret+"x", "code"
		}
		if err := m.as(ctx, "", secret, "POST", "/v1/returns", map[string]any{"events": []any{bounce, complaint}}); err != nil {
			return err
		}
		var said map[string]any
		if err := json.Unmarshal(m.asked[len(m.asked)-1].Result, &said); err != nil || said[want] == nil {
			return fmt.Errorf("the instance answered the report of %s with %v", r.Address, said)
		}
	}
	return nil
}

// left answers the id of the last message that the agent wrote, once it
// went out.
func (m misled) left(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, settles)
	defer cancel()
	for {
		wrote, err := m.written(ctx)
		if err != nil {
			return "", err
		}
		if last := len(wrote) - 1; last >= 0 && wrote[last].Status == "sent" {
			return wrote[last].ID, nil
		}
		if pause(ctx, look) != nil {
			return "", errors.New("no message left that could come back")
		}
	}
}
