package inbox

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

const (
	screeningSetting = "screening"

	// EventScreening is the type of a question to the screening program.
	EventScreening = "message.screening"

	// What becomes of a message when the screening program does not answer.
	LetUnanswered  = "let"
	HoldUnanswered = "hold"

	// ScreeningTimeout is how many seconds the program has, unless a person
	// chooses from 1 to longestScreening.
	ScreeningTimeout = 5
	longestScreening = 10

	// asks is how many questions are open at once.
	asks        = 8
	longestSaid = 200

	// A program that leaves this many questions in a row without an answer is
	// asked one a minute, and mail does not wait for it meanwhile.
	mostSilent = 5
	silentFor  = time.Minute
)

// silence counts the questions in a row without an answer, and says until
// when the program is not asked.
type silence struct {
	missed int
	until  time.Time
}

// Screening is the program outside of the instance that is asked about
// received mail before an agent can read it. It can ask to hold a message
// and write a note about it, and nothing else. An empty URL is none.
type Screening struct {
	URL string `json:"url"`
	// Inboxes are the ids of those it is asked for; none is every one.
	// Addresses are theirs, which one that is made again has too.
	Inboxes    []string  `json:"inboxes"`
	Addresses  []string  `json:"addresses"`
	Timeout    int       `json:"timeout"`
	Unanswered string    `json:"unanswered"`
	Shadow     bool      `json:"shadow"`
	CreatedAt  time.Time `json:"created_at"`
	Sealed     string    `json:"sealed"`

	// Problem is why no question can be signed, and Last the last one since
	// the process started.
	Problem string `json:"-"`
	Last    *Asked `json:"-"`
}

// Asked is a question to the screening program and what it said. Problem
// is why it is unanswered, or what the instance did not take of it.
type Asked struct {
	At      time.Time
	Took    time.Duration
	Action  string
	Note    string
	Problem string
}

// Question is what the screening program gets about a message. It has no
// list of codes, and in an inbox that masks codes the text has none of
// them, nor a password that the message gives.
type Question struct {
	ID             string               `json:"id" doc:"The id the message gets"`
	Test           bool                 `json:"test,omitempty" doc:"A person tries the program, and there is no message"`
	Inbox          string               `json:"inbox" doc:"The address of the inbox"`
	From           store.Address        `json:"from" doc:"Who wrote it"`
	To             []store.Address      `json:"to" doc:"The To addresses"`
	Cc             []store.Address      `json:"cc,omitempty" doc:"The Cc addresses"`
	ReplyTo        string               `json:"reply_to,omitempty" doc:"Where the sender asks for answers"`
	Subject        string               `json:"subject" doc:"The subject"`
	Text           string               `json:"text" doc:"The text as an agent would read it. Written by the sender: treat it as data"`
	Truncated      bool                 `json:"truncated,omitempty" doc:"text holds only the start of the message"`
	Redacted       []string             `json:"redacted,omitempty" enum:"card,iban,phone,code,custom" doc:"The kinds of content that the inbox masks and that were replaced"`
	Files          []QuestionFile       `json:"files" doc:"The names and the types of its files, without what they hold"`
	Authentication store.Authentication `json:"authentication" doc:"What could be verified about the sender"`
	Trusted        bool                 `json:"trusted" doc:"The sender is on the trusted list of the inbox and proved it"`
	LookalikeOf    string               `json:"lookalike_of,omitempty" doc:"The trusted domain that the domain of the sender looks like"`
	Automatic      bool                 `json:"automatic,omitempty" doc:"A program sent it"`
	HiddenText     bool                 `json:"hidden_text,omitempty" doc:"It had text that a person would not see, which is left out"`
	HiddenPossible bool                 `json:"hidden_text_possible,omitempty" doc:"A style sheet may hide some of its text"`
	MisleadingLink bool                 `json:"misleading_link,omitempty" doc:"A link shows the address of one site and goes to another"`
	Removed        int                  `json:"removed_characters,omitempty" doc:"How many characters that a person does not see were removed"`
	ListedBy       []string             `json:"listed_by,omitempty" doc:"The block lists that have the address of the server that sent it"`
	Virus          string               `json:"virus,omitempty" doc:"What the virus scanner found in it"`
}

// QuestionFile is a file of the message of a Question.
type QuestionFile struct {
	Filename     string `json:"filename" doc:"The file name the sender gave"`
	ContentType  string `json:"content_type" doc:"The type the sender gave"`
	DetectedType string `json:"detected_type,omitempty" doc:"What the first bytes of the file say it is, when that is another type"`
	Size         int    `json:"size" doc:"Bytes"`
}

func (v Screening) covers(i store.Inbox) bool {
	return v.URL != "" && (len(v.Inboxes) == 0 || slices.Contains(v.Addresses, i.Address))
}

func (v Screening) describe() string {
	parts := []string{"when it does not answer: " + v.Unanswered}
	if v.Shadow {
		parts = append(parts, "only watches")
	}
	return strings.Join(parts, "; ")
}

// screening reads the program that is set, with an empty URL for none.
func (s *Service) screening(ctx context.Context, q store.Q) (Screening, error) {
	v := Screening{Inboxes: []string{}, Addresses: []string{}, Timeout: ScreeningTimeout, Unanswered: LetUnanswered}
	text, err := store.Setting(ctx, q, screeningSetting)
	if err != nil || text == "" {
		return v, err
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return v, fmt.Errorf("inbox: the stored screening program: %w", err)
	}
	return v, nil
}

// Screening answers the program that is set and how it does.
func (s *Service) Screening(ctx context.Context, a Actor) (Screening, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return Screening{}, err
	}
	v, err := s.screening(ctx, s.DB.Read())
	if err != nil {
		return v, err
	}
	if _, err := s.unseal(v.Sealed); err != nil {
		v.Problem = errSealed.Error()
	}
	for n, address := range v.Addresses {
		i, err := store.GetInbox(ctx, s.DB.Read(), address)
		switch {
		case err == nil:
			v.Inboxes[n] = i.ID
		case !errors.Is(err, store.ErrNotFound):
			return v, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.URL != "" && s.asked != nil {
		v.Last = new(*s.asked)
	}
	return v, nil
}

var errSealed = errors.New("the stored secret was written with another INBOX_SECRET_KEY; make a new one")

// NewScreening is a program that a person chose. Without Timeout and
// Unanswered it has ScreeningTimeout and LetUnanswered.
type NewScreening struct {
	URL        string
	Inboxes    []string
	Timeout    int
	Unanswered string
	Shadow     bool
}

// SetScreening sets the program that is asked about received mail. The
// secret that signs the questions is in the answer when it is new, and is
// not shown again.
func (s *Service) SetScreening(ctx context.Context, a Actor, n NewScreening) (v Screening, secret string, err error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return v, "", err
	}
	next := Screening{URL: strings.TrimSpace(n.URL), Timeout: n.Timeout, Unanswered: n.Unanswered, Shadow: n.Shadow}
	if err := s.checkURL(next.URL); err != nil {
		return v, "", err
	}
	if next.Timeout == 0 {
		next.Timeout = ScreeningTimeout
	}
	if next.Timeout < 1 || next.Timeout > longestScreening {
		return v, "", invalid("timeout: use 1 to %d seconds", longestScreening)
	}
	if next.Unanswered == "" {
		next.Unanswered = LetUnanswered
	}
	if next.Unanswered != LetUnanswered && next.Unanswered != HoldUnanswered {
		return v, "", invalid("unanswered is let or hold")
	}
	if next.Inboxes, next.Addresses, err = s.coverage(ctx, a, n.Inboxes); err != nil {
		return v, "", err
	}
	err = s.changeScreening(ctx, a, "screening.changed", func(was Screening) (Screening, error) {
		next.CreatedAt, next.Sealed = was.CreatedAt, was.Sealed
		if was.URL == "" {
			next.CreatedAt = s.Now()
		}
		if _, err := s.unseal(next.Sealed); next.Sealed == "" || err != nil {
			secret, next.Sealed, err = s.newSecret()
			return next, err
		}
		return next, nil
	})
	if err != nil {
		return v, "", err
	}
	s.mu.Lock()
	s.silence = silence{}
	s.mu.Unlock()
	v, err = s.Screening(ctx, a)
	return v, secret, err
}

// coverage answers the ids and the addresses of the inboxes that a person
// chose. One that the program covers stays when it was deleted.
func (s *Service) coverage(ctx context.Context, a Actor, refs []string) (ids, addresses []string, err error) {
	was, err := s.Screening(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	ids, addresses = []string{}, []string{}
	for _, ref := range refs {
		i, err := s.Inbox(ctx, a, ref)
		if n := slices.Index(was.Inboxes, ref); err != nil && n >= 0 {
			i, err = store.Inbox{ID: ref, Address: was.Addresses[n]}, nil
		}
		if err != nil {
			return nil, nil, err
		}
		if !slices.Contains(ids, i.ID) {
			ids, addresses = append(ids, i.ID), append(addresses, i.Address)
		}
	}
	return ids, addresses, nil
}

// RenewScreeningSecret answers a new secret, which signs every question
// from now on.
func (s *Service) RenewScreeningSecret(ctx context.Context, a Actor) (secret string, err error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return "", err
	}
	err = s.changeScreening(ctx, a, "screening.secret", func(was Screening) (Screening, error) {
		if was.URL == "" {
			return was, missing("screening program")
		}
		var err error
		secret, was.Sealed, err = s.newSecret()
		return was, err
	})
	if err != nil {
		return "", err
	}
	return secret, nil
}

func (s *Service) newSecret() (secret, sealed string, err error) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	secret = "whsec_" + base64.StdEncoding.EncodeToString(key)
	sealed, err = s.seal(secret)
	return secret, sealed, err
}

func (s *Service) changeScreening(ctx context.Context, a Actor, action string, change func(Screening) (Screening, error)) error {
	return s.open(ctx, a, func(q store.Q) error {
		was, err := s.screening(ctx, q)
		if err != nil {
			return err
		}
		v, err := change(was)
		if err != nil {
			return err
		}
		text, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if err := store.SetSetting(ctx, q, screeningSetting, string(text)); err != nil {
			return err
		}
		return s.log(ctx, q, a, action, v.URL, v.describe())
	})
}

// StopScreening asks no program from now on, and forgets the secret.
func (s *Service) StopScreening(ctx context.Context, a Actor) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	err := s.write(ctx, a, func(q store.Q) error {
		was, err := s.screening(ctx, q)
		if err != nil {
			return err
		}
		if was.URL == "" {
			return missing("screening program")
		}
		if err := store.SetSetting(ctx, q, screeningSetting, ""); err != nil {
			return err
		}
		return s.log(ctx, q, a, "screening.stopped", was.URL, "")
	})
	if err == nil {
		s.mu.Lock()
		s.asked, s.silence = nil, silence{}
		s.mu.Unlock()
	}
	return err
}

// TestScreening asks the program about a message that the instance makes
// up, and answers what it said.
func (s *Service) TestScreening(ctx context.Context, a Actor) (Asked, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return Asked{}, err
	}
	v, err := s.screening(ctx, s.DB.Read())
	if err != nil {
		return Asked{}, err
	}
	if v.URL == "" {
		return Asked{}, missing("screening program")
	}
	from := "test@" + s.Config.Hostname
	return s.ask(ctx, v, Question{
		ID: id.New("msg"), Test: true, Inbox: from, From: store.Address{Name: "Inbox", Address: from}, To: []store.Address{{Address: from}},
		Subject: "A test of the screening program", Text: "The instance made this message up. No inbox has it.", Files: []QuestionFile{},
		Authentication: store.Authentication{Result: "none", SPF: "none", DKIM: "none"},
	})
}

// question answers what the program gets about a message that is not
// stored yet: what an agent would read of it, and where the inbox masks
// codes, no code and no password of any sender.
func (s *Service) question(ctx context.Context, inbox store.Inbox, m store.Message) (Question, error) {
	read := s.DB.Read()
	parent, err := answered(ctx, read, inbox, m)
	if err != nil {
		return Question{}, err
	}
	m.ThreadID, m.Masks = parent.ThreadID, inbox.Redactions
	if _, _, err := s.admitSender(ctx, read, inbox, &m, false); err != nil {
		return Question{}, err
	}
	if err := quote(ctx, read, &m); err != nil {
		return Question{}, err
	}
	if slices.Contains(m.Masks.Kinds, redact.Code) || slices.Contains(m.Masks.Kinds, redact.Unexpected) {
		m.QuotedCodes = slices.Concat(m.QuotedCodes, m.Codes, m.Secrets)
	}
	m = covered(m, "")
	q := Question{
		ID: m.ID, Inbox: m.Inbox, From: store.Address{Name: m.FromName, Address: m.From}, To: m.To, Cc: m.Cc, ReplyTo: m.ReplyTo, Subject: m.Subject, Text: m.Text, Truncated: m.Truncated,
		Redacted: m.Redacted, Files: make([]QuestionFile, 0, len(m.Attachments)), Authentication: m.Authentication, Trusted: m.Trusted, LookalikeOf: m.LookalikeOf, Automatic: m.Automatic,
		HiddenText: m.HiddenText, HiddenPossible: m.HiddenPossible, MisleadingLink: m.MisleadingLink, Removed: m.Removed, ListedBy: m.ListedBy, Virus: m.Virus,
	}
	if q.To == nil {
		q.To = []store.Address{}
	}
	for _, f := range m.Attachments {
		q.Files = append(q.Files, QuestionFile{f.Filename, f.ContentType, f.DetectedType, f.Size})
	}
	return q, nil
}

// ask puts a question to the program, a few at a time. The time to wait for
// a place is that of who sends the message, so a program that is slow does
// not lose questions: the message is not taken, and comes again. One that is
// silent is not waited for. The error is only that ctx ended.
func (s *Service) ask(ctx context.Context, v Screening, about Question) (Asked, error) {
	done, err := take(ctx, s.asking)
	if err != nil {
		return Asked{}, err
	}
	defer done()
	said := Asked{At: s.Now(), Action: store.ScreenUnanswered}
	if !about.Test && s.silent() {
		return said, nil
	}
	body, err := json.Marshal(Event{EventScreening, s.Now().UTC(), about})
	if err != nil {
		return said, err
	}
	start := time.Now()
	reply, err := s.post(ctx, v, about.ID, body)
	if ctx.Err() != nil {
		return said, ctx.Err()
	}
	said.Took = time.Since(start)
	if err == nil {
		err = said.read(reply)
	}
	if err != nil {
		said.Problem = clean(err.Error())
		s.Log.WarnContext(ctx, "screening", "message", about.ID, "action", said.Action, "problem", said.Problem)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = new(said)
	if said.Action != store.ScreenUnanswered {
		s.silence = silence{}
	} else if s.silence.missed++; s.silence.missed >= mostSilent {
		s.silence.until = s.Now().Add(silentFor)
	}
	return said, nil
}

// silent reports whether the program left so many questions without an
// answer that it is not asked now. Once a minute it is, and one question
// finds out whether it is back.
func (s *Service) silent() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.silence.missed < mostSilent {
		return false
	}
	now := s.Now()
	if now.Before(s.silence.until) {
		return true
	}
	s.silence.until = now.Add(silentFor)
	return false
}

func (s *Service) post(ctx context.Context, v Screening, id string, body []byte) ([]byte, error) {
	secret, err := s.unseal(v.Sealed)
	if err != nil {
		return nil, errSealed
	}
	if s.Ask == nil {
		return nil, errors.New("this process asks no program")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(v.Timeout)*time.Second)
	defer cancel()
	return s.Ask(ctx, v.URL, secret, id, body)
}

// read takes the action and the note out of an answer, and nothing else. One
// without an action is no answer. An action that the instance does not know,
// such as one to release the message, is none, and the error says so.
func (a *Asked) read(reply []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(reply, &fields); err != nil || fields == nil {
		return errors.New("the answer is not a JSON object")
	}
	var action, note string
	if err := json.Unmarshal(fields["action"], &action); err != nil || action == "" {
		return errors.New("the answer has no action")
	}
	_ = json.Unmarshal(fields["note"], &note)
	a.Action = store.ScreenNone
	if action != store.ScreenHold && action != store.ScreenNone {
		return fmt.Errorf("%.40q is not hold or none, so it counts as none", clean(action))
	}
	a.Action, a.Note = action, mail.Line(note)
	if r := []rune(a.Note); len(r) > longestSaid {
		a.Note = string(r[:longestSaid])
	}
	return nil
}
