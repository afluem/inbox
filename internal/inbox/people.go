package inbox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	netmail "net/mail"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	// InvitationLifetime is how long an invitation works.
	InvitationLifetime = 7 * day

	// PasswordLinkLifetime is how long a link to choose a new password
	// works.
	PasswordLinkLifetime = day

	invitationPrefix = "ibx_join_"
	passwordPrefix   = "ibx_pass_"
)

// Invited is a new invitation: the address that accepts it, whether the
// instance mailed it, and why not when it tried.
type Invited struct {
	store.PasswordLink

	URL     string
	Mailed  bool
	Problem string
}

// People answers everybody who has an account.
func (s *Service) People(ctx context.Context, a Actor) ([]store.Account, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListAccounts(ctx, s.DB.Read(), s.site())
}

// Invitations answers who was invited and did not join yet.
func (s *Service) Invitations(ctx context.Context, a Actor) ([]store.PasswordLink, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListInvitations(ctx, s.DB.Read())
}

// reaches answers an error unless a role may have a list of inboxes. An
// administrator sees every inbox, since one who changes what people may do
// could lift a limit of their own.
func reaches(role string, inboxes []string) error {
	if !slices.Contains(Roles, role) {
		return invalid("role is reader, approver or admin")
	}
	if role == store.RoleAdmin && len(inboxes) > 0 {
		return invalid("inboxes: an administrator sees every inbox")
	}
	return nil
}

// Invite makes a link with which somebody chooses a password and joins,
// in place of an earlier one for the same address, and mails it when the
// instance sends mail. An address of the instance is refused: agents read
// the mail that arrives there, and could join.
func (s *Service) Invite(ctx context.Context, a Actor, email, role string, inboxes []string) (Invited, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return Invited{}, err
	}
	p, err := netmail.ParseAddress(email)
	if err != nil || !deliverable(p.Address) {
		return Invited{}, invalid("email: %q is not an email address", email)
	}
	if err := reaches(role, inboxes); err != nil {
		return Invited{}, err
	}
	earlier, err := store.ListInvitations(ctx, s.DB.Read())
	if err != nil {
		return Invited{}, err
	}
	var had []string
	for _, l := range earlier {
		if strings.EqualFold(l.Email, p.Address) {
			had = l.Inboxes
		}
	}
	ids, err := s.keepIDs(ctx, a, inboxes, had)
	if err != nil {
		return Invited{}, err
	}
	token, now := id.Secret(invitationPrefix), s.Now()
	v := Invited{URL: s.Config.PublicURL + "/join#" + token, PasswordLink: store.PasswordLink{
		ID: id.New("inv"), Email: strings.ToLower(p.Address), Role: role, Inboxes: ids, CreatedBy: a.Name, CreatedAt: now, ExpiresAt: now.Add(InvitationLifetime),
	}}
	err = s.open(ctx, a, func(q store.Q) error {
		own, err := store.DomainNames(ctx, q)
		if err != nil {
			return err
		}
		if _, domain, _ := strings.Cut(v.Email, "@"); slices.Contains(own, domain) {
			return invalid("email: %s is an address of this instance, whose mail agents may read; use another one", v.Email)
		}
		if _, err := store.AccountByEmail(ctx, q, v.Email); !errors.Is(err, store.ErrNotFound) {
			if err != nil {
				return err
			}
			return refuse(http.StatusConflict, "person_exists", "%s is here already; change what they may do instead", v.Email)
		}
		if err := store.SaveLink(ctx, q, v.PasswordLink, id.Hash(token)); err != nil {
			return err
		}
		return s.log(ctx, q, a, "person.invited", v.Email, s.described(ctx, q, role, ids))
	})
	if err != nil || s.Relay() == nil {
		return v, err
	}
	taken, _, err := s.Local(ctx, []string{s.noticeFrom()})
	switch {
	case err != nil:
		v.Problem = err.Error()
	case len(taken) > 0:
		v.Problem = s.noticeFrom() + " is an inbox here, and agents would read the link in an answer to this mail"
	default:
		v.Problem = s.mailInvitation(ctx, v)
	}
	v.Mailed = v.Problem == ""
	return v, nil
}

// keepIDs answers the ids of inboxes for the list of somebody who had some
// before. One they had may stay after it was deleted: without it an empty
// list would give them every inbox.
func (s *Service) keepIDs(ctx context.Context, a Actor, refs, had []string) ([]string, error) {
	has := func(ref string) bool { return slices.Contains(had, ref) }
	ids, err := s.inboxIDs(ctx, a, slices.DeleteFunc(slices.Clone(refs), has))
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if has(ref) && !slices.Contains(ids, ref) {
			ids = append(ids, ref)
		}
	}
	return ids, nil
}

// described says in the activity log what a person may do and where.
func (s *Service) described(ctx context.Context, q store.Q, role string, inboxes []string) string {
	if len(inboxes) == 0 {
		return roleNames[role]
	}
	list, err := store.ListInboxes(ctx, q, inboxes, "", "", len(inboxes))
	if err != nil {
		return roleNames[role]
	}
	var names []string
	for _, i := range list {
		names = append(names, i.Address)
	}
	return roleNames[role] + " of " + strings.Join(names, ", ")
}

var roleDoes = map[string]string{
	store.RoleReader:   "You read the mail of its agents.",
	store.RoleApprover: "You read the mail of its agents, and approve what they send and what they may read.",
	store.RoleAdmin:    "You manage the instance: its people, its inboxes and what its agents may do.",
}

func (s *Service) mailInvitation(ctx context.Context, v Invited) (problem string) {
	ctx, cancel := context.WithTimeout(ctx, noticeTimeout)
	defer cancel()
	raw, err := mail.Compose(mail.Outgoing{
		From: store.Address{Name: "Inbox", Address: s.noticeFrom()}, To: []store.Address{{Address: v.Email}},
		Subject:   v.CreatedBy + " invited you to " + s.Config.Hostname,
		MessageID: id.New("invitation") + "@" + s.Config.Hostname, Date: v.CreatedAt, Automatic: mail.Generated,
		Text: fmt.Sprintf("%s invited you to the inboxes at %s, as %s. %s\n\nChoose a password to join:\n%s\n\nThe link works once, until %s. If you do not expect this, ignore it.\n",
			v.CreatedBy, s.Config.Hostname, roleNames[v.Role], roleDoes[v.Role], v.URL, v.ExpiresAt.Format("2 January 2006, 15:04 MST")),
	})
	if err != nil {
		return err.Error()
	}
	res, err := s.Submit(ctx, s.noticeFrom(), []string{v.Email}, strings.NewReader(string(raw)))
	switch {
	case err != nil:
		return trouble(*s.Relay(), err)
	case len(res.Refused) > 0:
		return strings.Join(res.Refused, "; ")
	}
	return ""
}

// Uninvite ends an invitation nobody accepted.
func (s *Service) Uninvite(ctx context.Context, a Actor, ref string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		email, err := store.DeleteInvitation(ctx, q, ref)
		if err != nil {
			_, err := found(0, err, "invitation")
			return err
		}
		return s.log(ctx, q, a, "person.uninvited", email, "")
	})
}

var errLastAdmin = &Error{Status: http.StatusConflict, Code: "last_admin", Detail: "this is the only administrator; make somebody else one first"}

// leaves ends the part of an administrator who leaves it: the links they
// made stop working, so none brings them back. The last one cannot leave.
func (s *Service) leaves(ctx context.Context, q store.Q, p store.Account) error {
	if p.Role != store.RoleAdmin {
		return nil
	}
	other, err := store.OtherAdmin(ctx, q, p.ID)
	if err != nil {
		return err
	}
	if !other {
		return errLastAdmin
	}
	return store.DeleteLinksBy(ctx, q, p.Email)
}

// ChangePerson sets what a person may do and in which inboxes, from their
// next request on; a nil argument keeps its value.
func (s *Service) ChangePerson(ctx context.Context, a Actor, ref string, role *string, inboxes *[]string) (store.Account, error) {
	var p store.Account
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return p, err
	}
	p, err := foundPerson(store.GetAccount(ctx, s.DB.Read(), ref))
	if err != nil {
		return p, err
	}
	var ids []string
	if inboxes != nil {
		if ids, err = s.keepIDs(ctx, a, *inboxes, p.Inboxes); err != nil {
			return p, err
		}
	}
	err = s.write(ctx, a, func(q store.Q) error {
		var err error
		if p, err = foundPerson(store.GetAccount(ctx, q, ref)); err != nil {
			return err
		}
		next := p
		if role != nil {
			next.Role = *role
		}
		switch {
		case inboxes != nil:
			next.Inboxes = ids
		case next.Role == store.RoleAdmin:
			next.Inboxes = []string{}
		}
		if err := reaches(next.Role, next.Inboxes); err != nil {
			return err
		}
		if next.Role == p.Role && slices.Equal(next.Inboxes, p.Inboxes) {
			return nil
		}
		if !person(p).covers(person(next)) {
			if err := s.proved(ctx, q, a); err != nil {
				return err
			}
		}
		if p.Role != next.Role {
			if err := s.leaves(ctx, q, p); err != nil {
				return err
			}
		}
		p = next
		if err := store.SaveAccess(ctx, q, p); err != nil {
			return err
		}
		return s.log(ctx, q, a, "person.changed", p.Email, s.described(ctx, q, p.Role, p.Inboxes))
	})
	if err == nil {
		p.Passkeys, err = store.CountPasskeys(ctx, s.DB.Read(), p.ID, s.site())
	}
	return p, err
}

// RemovePerson ends the account of a person and logs them out everywhere.
// What they decided stays in the history, and the keys and agents an
// administrator connected keep working.
func (s *Service) RemovePerson(ctx context.Context, a Actor, ref string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		p, err := foundPerson(store.GetAccount(ctx, q, ref))
		if err != nil {
			return err
		}
		if err := s.leaves(ctx, q, p); err != nil {
			return err
		}
		if err := store.DeleteAccount(ctx, q, p.ID); err != nil {
			return err
		}
		return s.log(ctx, q, a, "person.removed", p.Email, "")
	})
}

// PasswordLink makes a link with which another person who has an account
// chooses a new password. The old one works until then.
func (s *Service) PasswordLink(ctx context.Context, a Actor, ref string) (url string, ends time.Time, err error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return "", ends, err
	}
	if ref == a.ID {
		return "", ends, refuse(http.StatusConflict, "own_account", "this is you; change your password in Settings")
	}
	token, now := id.Secret(passwordPrefix), s.Now()
	ends = now.Add(PasswordLinkLifetime)
	err = s.open(ctx, a, func(q store.Q) error {
		p, err := foundPerson(store.GetAccount(ctx, q, ref))
		if err != nil {
			return err
		}
		l := store.PasswordLink{ID: id.New("lnk"), Email: p.Email, AccountID: p.ID, Role: p.Role, Inboxes: p.Inboxes, CreatedBy: a.Name, CreatedAt: now, ExpiresAt: ends}
		if err := store.SaveLink(ctx, q, l, id.Hash(token)); err != nil {
			return err
		}
		return s.log(ctx, q, a, "person.password_link", p.Email, "")
	})
	return s.Config.PublicURL + "/password#" + token, ends, err
}

var errLinkEnded = &Error{Status: http.StatusGone, Code: "link_ended", Detail: "this link was used, replaced or is too old; ask an administrator for a new one"}

func openLink(l store.PasswordLink, err error) (store.PasswordLink, error) {
	if errors.Is(err, store.ErrNotFound) {
		return l, errLinkEnded
	}
	return l, err
}

// Link answers what a link is for, to whoever has it.
func (s *Service) Link(ctx context.Context, token string) (store.PasswordLink, error) {
	return openLink(store.LinkByToken(ctx, s.DB.Read(), id.Hash(token), s.Now()))
}

// UseLink sets the password that who has a link chose, which ends the
// link, and logs them in. An invitation makes their account; a new
// password logs them out everywhere else and removes their passkeys.
func (s *Service) UseLink(ctx context.Context, token, password string) (session string, err error) {
	if _, err := s.Link(ctx, token); err != nil {
		return "", err
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return "", err
	}
	err = s.DB.Write(ctx, func(q store.Q) error {
		l, err := openLink(store.LinkByToken(ctx, q, id.Hash(token), s.Now()))
		if err != nil {
			return err
		}
		if l.AccountID != "" {
			if err := s.recover(ctx, q, l.AccountID, hash); err != nil {
				return err
			}
			p, err := store.GetAccount(ctx, q, l.AccountID)
			if err != nil {
				return err
			}
			if session, err = s.session(ctx, q, p); err != nil {
				return err
			}
			return s.log(ctx, q, person(p), "account.password_reset", p.Email, "")
		}
		if err := store.DeleteLink(ctx, q, l.ID); err != nil {
			return err
		}
		p := store.Account{ID: id.New("acc"), Email: l.Email, PasswordHash: hash, Role: l.Role, Inboxes: l.Inboxes, CreatedAt: s.Now()}
		if err := store.InsertAccount(ctx, q, p); err != nil {
			return err
		}
		if session, err = s.session(ctx, q, p); err != nil {
			return err
		}
		return s.log(ctx, q, person(p), "account.created", p.Email, "invited by "+l.CreatedBy)
	})
	return session, err
}
