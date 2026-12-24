package httpapi

import (
	"context"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// Person is somebody who logs in to the console.
type Person struct {
	ID         string     `json:"id" doc:"The id of the person"`
	Email      string     `json:"email" doc:"The email address they log in with, which the history and the activity log name"`
	Role       string     `json:"role" enum:"reader,approver,admin" doc:"What they may do. A reader reads mail, also what is held. An approver also approves, rejects, releases, writes, and deletes held mail. An admin does everything"`
	Inboxes    []string   `json:"inboxes" doc:"The ids of the only inboxes they see; empty is every inbox. An admin sees every inbox"`
	You        bool       `json:"you" doc:"It is who asks"`
	CreatedAt  time.Time  `json:"created_at" doc:"When they joined"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty" doc:"When they last used the console, to the minute"`
	Passkeys   int        `json:"passkeys" doc:"How many passkeys they have. With one, their password alone does not log them in"`
}

// PersonList is everybody who logs in to the console.
type PersonList struct {
	Data []Person `json:"data" doc:"The people, by email address"`
}

// PersonChanges are what a person may do from now on.
type PersonChanges struct {
	Role    *string   `json:"role,omitempty" enum:"reader,approver,admin" doc:"The new role. An admin loses their limit to some inboxes"`
	Inboxes *[]string `json:"inboxes,omitempty" doc:"The ids or addresses of the only inboxes they see, replacing the list; empty is every inbox"`
}

// Invitation is a link with which somebody joins.
type Invitation struct {
	ID        string    `json:"id" doc:"The id of the invitation"`
	Email     string    `json:"email" doc:"Who is invited"`
	Role      string    `json:"role" enum:"reader,approver,admin" doc:"What they will do"`
	Inboxes   []string  `json:"inboxes" doc:"The ids of the only inboxes they will see; empty is every inbox"`
	InvitedBy string    `json:"invited_by" doc:"Who invited them"`
	CreatedAt time.Time `json:"created_at" doc:"When they were invited"`
	ExpiresAt time.Time `json:"expires_at" doc:"When the link ends. It stays in this list for 30 days after"`
}

// InvitationList is who was invited and did not join yet.
type InvitationList struct {
	Data []Invitation `json:"data" doc:"The invitations, by email address"`
}

// NewInvitation invites somebody.
type NewInvitation struct {
	Email   string   `json:"email" maxLength:"320" example:"marina@example.com" doc:"The address they will log in with. One of the instance is refused, since agents may read its mail"`
	Role    string   `json:"role" enum:"reader,approver,admin" doc:"What they will do"`
	Inboxes []string `json:"inboxes,omitempty" doc:"The ids or addresses of the only inboxes they will see; without it, all. An admin sees all"`
}

// CreatedInvitation is a new invitation with its link.
type CreatedInvitation struct {
	Invitation
	Link    string `json:"link" doc:"The address that accepts the invitation, shown once. It works once"`
	Mailed  bool   `json:"mailed" doc:"The instance mailed the link to them"`
	Problem string `json:"problem,omitempty" doc:"Why the mail did not leave. The link works all the same"`
}

// PasswordLink is a link with which a person chooses a new password.
type PasswordLink struct {
	Link      string    `json:"link" doc:"The address, shown once. It works once"`
	ExpiresAt time.Time `json:"expires_at" doc:"When it ends"`
}

// LinkToken is the end of a link, after its #.
type LinkToken struct {
	Token string `json:"token" maxLength:"200" doc:"What stands after the # of the link"`
}

// LinkUse is the password a person chose with a link.
type LinkUse struct {
	Token    string `json:"token" maxLength:"200" doc:"What stands after the # of the link"`
	Password string `json:"password" doc:"At least 12 characters"`
}

// LinkPurpose is what a link is for.
type LinkPurpose struct {
	Kind      string    `json:"kind" enum:"invitation,password" doc:"invitation makes an account; password sets a new one for it"`
	Email     string    `json:"email" doc:"The address to log in with"`
	Role      string    `json:"role" enum:"reader,approver,admin" doc:"What the person may do"`
	CreatedBy string    `json:"created_by" doc:"Who made the link"`
	Hostname  string    `json:"hostname" doc:"The name of the instance"`
	ExpiresAt time.Time `json:"expires_at" doc:"When it ends"`
}

func personView(p store.Account, a inbox.Actor) Person {
	return Person{p.ID, p.Email, p.Role, p.Inboxes, p.ID == a.ID, p.CreatedAt, used(p.LastSeenAt), p.Passkeys}
}

func invitationView(l store.PasswordLink) Invitation {
	return Invitation{l.ID, l.Email, l.Role, l.Inboxes, l.CreatedBy, l.CreatedAt, l.ExpiresAt}
}

func (s *server) people(api huma.API) {
	add(s, api, route{"GET", "/v1/people", "listPeople", admin, tagConsole, "List who logs in to the console", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[PersonList], error) {
		list, err := s.People(ctx, a)
		return answer(PersonList{views(list, func(p store.Account) Person { return personView(p, a) })}, err)
	})
	add(s, api, route{"PATCH", "/v1/people/{id}", "updatePerson", admin, tagConsole, "Change what a person may do", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body PersonChanges
	}) (*out[Person], error) {
		p, err := s.ChangePerson(ctx, a, r.ID, r.Body.Role, r.Body.Inboxes)
		return answer(personView(p, a), err)
	})
	add(s, api, route{"DELETE", "/v1/people/{id}", "removePerson", admin, tagConsole, "Remove a person and log them out", 204, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.RemovePerson(ctx, a, r.ID)
	})
	add(s, api, route{"POST", "/v1/people/{id}/password-link", "createPasswordLink", admin, tagConsole, "Make a link with which another person chooses a new password", 201, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *ByID) (*out[PasswordLink], error) {
		link, ends, err := s.PasswordLink(ctx, a, r.ID)
		return answer(PasswordLink{link, ends}, err)
	})
	add(s, api, route{"GET", "/v1/invitations", "listInvitations", admin, tagConsole, "List who was invited and did not join yet", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[InvitationList], error) {
		list, err := s.Invitations(ctx, a)
		return answer(InvitationList{views(list, invitationView)}, err)
	})
	add(s, api, route{"POST", "/v1/invitations", "createInvitation", admin, tagConsole, "Invite somebody, or make a new link for who was invited", 201, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *in[NewInvitation]) (*out[CreatedInvitation], error) {
		v, err := s.Invite(ctx, a, r.Body.Email, r.Body.Role, r.Body.Inboxes)
		return answer(CreatedInvitation{invitationView(v.PasswordLink), v.URL, v.Mailed, v.Problem}, err)
	})
	add(s, api, route{"DELETE", "/v1/invitations/{id}", "deleteInvitation", admin, tagConsole, "Withdraw an invitation", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.Uninvite(ctx, a, r.ID)
	})
	add(s, api, route{"POST", "/v1/links/open", "openLink", anyone, tagConsole, "Get what a link is for", 200, 0, []int{410, 429}}, func(ctx context.Context, _ inbox.Actor, r *struct {
		Visitor
		Body LinkToken
	}) (*out[LinkPurpose], error) {
		if !s.tokens.allow(s.client(r.request)) {
			return nil, errHurry(time.Second)
		}
		l, err := s.Link(ctx, r.Body.Token)
		kind := "invitation"
		if l.AccountID != "" {
			kind = "password"
		}
		return answer(LinkPurpose{kind, l.Email, l.Role, l.CreatedBy, s.Config.Hostname, l.ExpiresAt}, err)
	})
	add(s, api, route{"POST", "/v1/links/use", "useLink", anyone, tagConsole, "Choose a password with a link, and log in", 204, 0, []int{410, 429}}, func(ctx context.Context, _ inbox.Actor, r *struct {
		Visitor
		Body LinkUse
	}) (*cookied, error) {
		if err := s.hurry(r.Visitor); err != nil {
			return nil, err
		}
		token, err := s.UseLink(ctx, r.Body.Token, r.Body.Password)
		return s.cookie(token), err
	})
}
