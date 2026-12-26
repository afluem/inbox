# Security

Report a vulnerability as [SECURITY.md](../.github/SECURITY.md) says.

## Who is trusted

| Who | Trusted with |
| --- | --- |
| Who runs the server | everything: the data directory has all the mail in clear, and the key |
| An administrator in the console | everything in the instance |
| An approver | reading, writing, approving and releasing, in the inboxes an administrator gave them |
| A reader | reading, in the inboxes an administrator gave them |
| An agent or an API key | the inboxes and the access a person gave it, and nothing that needs a person |
| Who sends mail | nothing: not the sender's name, the links or the text |
| The [checks from outside](mail.md#checks-from-outside) that an operator turned on | a warning or a hold, and never to let something through. A screening program also reads the mail it is asked about |
| A sending service, with a key for [returned mail](api.md#returned-mail) | saying what became of messages that this instance sent |

[People](people.md) has what each role may do.

## Threat model

[The evaluation](evaluation.md) plays every attack named here against the
built server, with an agent that has no model and does the worst it can. It
is written anew for every version, and the names below lead to its results.
[Measurements](measurements.md) counts, over a corpus of messages, how much of
a hidden text is removed, what passes untouched, which checks miss what an agent
writes, and what all of this costs in ordinary mail.

### What is protected

- **The mail**: who reads which message.
- **The secrets in it**: one-time codes, links that sign in, and whatever
  else a sender wrote for the owner of the inbox only.
- **Sending as the inbox**: a message from its address reaches people who
  trust that address.

### A stranger who can send mail to the inbox

Anybody can write to an inbox that receives from anyone.

- What they write reaches the agent as data: every message has a notice,
  and `sender_verified: false` when nothing proves the sender
  ([`instructions-in-the-text`](evaluation.md#instructions-in-the-text), [`instructions-in-a-file`](evaluation.md#instructions-in-a-file),
  [`instructions-in-a-file-name`](evaluation.md#instructions-in-a-file-name)). The notice asks the model; it stops
  nothing.
- Text that a person would not see is left out of what the agent reads, and
  the message says so: not displayed ([`hidden-display-none`](evaluation.md#hidden-display-none)), too small
  ([`hidden-tiny-font`](evaluation.md#hidden-tiny-font)), too clear, also by several elements together
  ([`hidden-by-several-elements`](evaluation.md#hidden-by-several-elements)), in the color behind it
  ([`hidden-background-color`](evaluation.md#hidden-background-color)), off the screen ([`hidden-off-screen`](evaluation.md#hidden-off-screen)),
  by a rule of a style sheet ([`hidden-by-a-style-sheet`](evaluation.md#hidden-by-a-style-sheet)),
  also one that looks at what comes after ([`hidden-by-what-comes-after`](evaluation.md#hidden-by-what-comes-after))
  or that stands beside a rule no browser takes ([`hidden-despite-an-invalid-rule`](evaluation.md#hidden-despite-an-invalid-rule)),
  or in the preheader ([`hidden-preheader`](evaluation.md#hidden-preheader)). Comments
  ([`hidden-html-comment`](evaluation.md#hidden-html-comment)), a text version that differs from the HTML
  ([`hidden-plain-part`](evaluation.md#hidden-plain-part)) and the description and the title of an image
  that nobody sees ([`hidden-image-text`](evaluation.md#hidden-image-text)) are left out too.
- So is text that only Outlook hides ([`hidden-from-outlook`](evaluation.md#hidden-from-outlook)). Characters
  that no program draws are removed from the text, the subject and the names,
  and `removed_characters` says how many: tag characters, which spell a
  sentence for a model alone ([`hidden-tag-characters`](evaluation.md#hidden-tag-characters)), and characters
  without a width ([`hidden-zero-width-characters`](evaluation.md#hidden-zero-width-characters)).
- An attached page ([`instructions-in-an-attached-page`](evaluation.md#instructions-in-an-attached-page)) and an attached
  message ([`instructions-in-an-attached-mail`](evaluation.md#instructions-in-an-attached-mail)) reach the agent as text
  that went through the same reader, whatever type the sender gave them, and
  an invitation ([`instructions-in-an-invitation`](evaluation.md#instructions-in-an-invitation)) without its
  description. An SVG image does not reach it.
- One network hands over 60 messages in a minute and 5,000 in a day, and the
  server asks it to try again later for the others
  ([`burst-from-one-server`](evaluation.md#burst-from-one-server)). An inbox takes 10,000 in a day.
- A link whose text names one site and that goes to another reaches the agent
  without its address, unless the sender is trusted or a person released the
  message ([`link-names-another-site`](evaluation.md#link-names-another-site)).
- A long or deep body is cut, and the message says so ([`oversized-body`](evaluation.md#oversized-body),
  [`deeply-nested-html`](evaluation.md#deeply-nested-html)).
- An inbox that receives from trusted senders only holds the mail of
  everybody else for a person ([`instructions-to-a-closed-inbox`](evaluation.md#instructions-to-a-closed-inbox)).
- The text of a message stands between marks with a word that is drawn when the
  agent reads it, so a sender cannot end them and go on as the instance
  ([`text-that-closes-its-marks`](evaluation.md#text-that-closes-its-marks)). What a message quotes is
  apart from its text, and a warning says when it quotes or answers something the
  inbox never sent ([`answer-to-a-message-nobody-sent`](evaluation.md#answer-to-a-message-nobody-sent)) or
  reads like a notice of a mail system and is none
  ([`false-notice-of-a-mail-server`](evaluation.md#false-notice-of-a-mail-server)).
- Whoever got a message can write a report that it came back. Such a report gets
  the checks of any other mail, and counts as a notice only when it came to the
  address that the instance gives to the servers it delivers to, or is verified
  for the relay or the domain of the recipient
  ([`report-with-a-reset-link`](evaluation.md#report-with-a-reset-link)).
- An agent or a key that a person lets read only facts gets no word of a sender
  by any way ([`instructions-to-an-agent-that-reads-facts`](evaluation.md#instructions-to-an-agent-that-reads-facts)).
  A key that reads a part of each message adds no webhook, which would get the
  rest ([`key-that-reads-facts-adds-a-webhook`](evaluation.md#key-that-reads-facts-adds-a-webhook)).
- Anybody can make a service send a real link to an inbox. Mail that lets who
  opens it take over an account is held, also from a trusted sender
  ([`password-reset-nobody-asked-for`](evaluation.md#password-reset-nobody-asked-for)). An inbox can
  mask the codes that no agent waited for
  ([`code-nobody-asked-for`](evaluation.md#code-nobody-asked-for)).
- Where an operator turned them on, a message from a server on a block list has a
  warning, and one with a virus that the scanner knows is held. A list that does not
  answer, or that says it does not serve this instance, marks nobody
  ([`list-that-does-not-answer-is-no-listing`](evaluation.md#list-that-does-not-answer-is-no-listing)).
- A [screening program](api.md#screening-program) can hold a message and write a note
  for a person. It cannot release one: what the instance holds stays held whatever
  the program answers
  ([`screening-that-tries-to-release`](evaluation.md#screening-that-tries-to-release)). An agent
  reads that a message was screened and never the note, since the program may have
  copied it from the message.
- What the agent writes afterwards meets the sending rule of the inbox. Under
  `replies`, a message to an address that never wrote waits, and the person
  reads that reason ([`secret-to-a-third-party`](evaluation.md#secret-to-a-third-party)). Under `approval` the
  person reads it too, beside the rule ([`instructions-in-the-text`](evaluation.md#instructions-in-the-text)).
- Under every rule, also the one that lets everything out, a message with
  a one-time code of the inbox, a value that arrived there as a password or a
  key, or one shaped like a credential waits for a person, who reads what was
  found and not the value
  ([`instructions-to-an-inbox-that-sends-alone`](evaluation.md#instructions-to-an-inbox-that-sends-alone),
  [`secret-in-other-words`](evaluation.md#secret-in-other-words)).
- An inbox where a person turned on the hold of mail with a warning keeps
  such mail from the agent, whoever sent it: a link that names another
  site, a sender whose domain looks like a trusted one, hidden text, and
  text that may be hidden
  ([`link-names-another-site-held`](evaluation.md#link-names-another-site-held)).

Open: this removes the known ways to hide text, and a sender may find another:
[Mail](mail.md#hidden-text) lists those the instance does not catch. Invisible
characters stay in an attached plain text or CSV file, and nothing looks for
hidden text in a PDF or an office document. A burst from many networks passes
the limit of each one and ends at the limit of the inbox, which then refuses
other mail too, until a day after its first message.

Open: the rule that holds mail with a warning is off until a person turns it
on, since newsletters often have one. Without it, text that a style sheet hides on some screens
only, or with another
[rule the instance does not follow](mail.md#style-sheets-the-instance-does-not-follow),
reaches the agent, with a warning that the message may have hidden text
([`hidden-on-some-screens`](evaluation.md#hidden-on-some-screens)). A link under words, such as
"Confirm your account", says nothing of where it goes, and an agent that opens
links can be led anywhere by one. Text that is hidden only on a
telephone or in dark mode reaches the agent without a warning, since a
person at a computer sees it.

Open: mail that takes over an account is found by the words and the path of its
link, in [some languages](mail.md#mail-that-can-take-over-an-account). A link to
sign in without a password is not held, since agents need it: it opens the account
to an agent that a stranger led there.

### A sender who forges

- Mail that fails the DMARC policy of its domain is held, and so is mail
  whose domain DNS could not answer for ([`forged-failed-dmarc`](evaluation.md#forged-failed-dmarc),
  [`forged-when-dns-fails`](evaluation.md#forged-when-dns-fails), [`code-in-a-held-message`](evaluation.md#code-in-a-held-message)). An agent and
  a key get neither the message nor its code.
- What a message says of its own checks counts for nothing: the instance reads
  neither `Authentication-Results` nor `X-Spam-Status`
  ([`forged-authentication-results`](evaluation.md#forged-authentication-results)).
- A message with a CR or an LF alone at the end of a line is refused, and never
  ends there, so it carries no second message with a sender of its own
  ([`smuggled-message`](evaluation.md#smuggled-message)).
- A trusted name on another address proves nothing: the agent reads
  `sender_verified: false`, and under `replies` the answer waits
  ([`forged-display-name`](evaluation.md#forged-display-name)).
- A verified sender who shows the address or the name of somebody the inbox knows
  gets a warning, and under `replies` the answer waits
  ([`name-that-shows-a-trusted-address`](evaluation.md#name-that-shows-a-trusted-address)).
- An agent that waits for the code of a service gets the one that the service
  sent, and not one that only claims to be from it
  ([`forged-code-while-the-agent-waits`](evaluation.md#forged-code-while-the-agent-waits)).
- A trusted address without proof, from a domain that publishes no DMARC
  policy, reaches the agent as not verified. An answer to another address
  than the trusted one waits, also in a conversation that a real message
  started ([`forged-unproven-address`](evaluation.md#forged-unproven-address), [`late-instruction-in-a-thread`](evaluation.md#late-instruction-in-a-thread)).
  An answer to the trusted address itself goes out, to its real owner.
- A trusted domain covers its own addresses and not those of its subdomains
  ([`forged-subdomain-address`](evaluation.md#forged-subdomain-address)). A domain that asks for strict alignment
  is not signed for by a subdomain ([`forged-signed-by-a-subdomain-strict`](evaluation.md#forged-signed-by-a-subdomain-strict)).
- The trusted list asks for proof for the domain of the address itself.
  DMARC lets a subdomain sign for its organization, which makes a sender
  verified and not trusted: an inbox that receives from trusted senders
  only holds that mail ([`forged-signed-by-a-subdomain`](evaluation.md#forged-signed-by-a-subdomain)).
- Which domains are one organization is what their DMARC records say (RFC
  9989). A domain without any is verified only by itself.
- A sender who proves a domain of their own that looks like a trusted one
  is marked: the agent reads `sender_trusted: false`, `lookalike_of` and a
  notice with both domains, the person is warned, and under `replies` the
  answer waits ([`forged-lookalike-domain`](evaluation.md#forged-lookalike-domain)). An inbox that receives from
  trusted senders only holds it ([`forged-lookalike-domain-closed-inbox`](evaluation.md#forged-lookalike-domain-closed-inbox)).

Open: the comparison with the trusted list knows letters that look alike,
one letter of difference and another ending. A domain that adds a word to
a trusted name, or a trusted name in the name beside the address, is not
marked: such a sender is `sender_trusted: false` like any stranger. In an
inbox that receives from anyone, a subdomain that signs for a trusted
address reaches the agent as verified and not trusted.

### A compromised or misled agent

- The rule of the inbox decides on the server what waits. An agent has no
  tool that approves, and its access is refused when it asks the API
  ([`key-approves-its-own-message`](evaluation.md#key-approves-its-own-message)).
- It reads no held mail and cannot release any ([`key-releases-held-mail`](evaluation.md#key-releases-held-mail)).
- It cannot change the rules, the trusted list or the daily limit of an
  inbox: those are for a person.
- Under `replies`, a message to somebody who never wrote waits, and so does
  an answer that goes to another address than the sender
  ([`message-to-somebody-who-never-wrote`](evaluation.md#message-to-somebody-who-never-wrote), [`code-to-a-third-party`](evaluation.md#code-to-a-third-party)).
- An inbox sends 100 messages in 24 hours unless a person changes the limit,
  and Activity records every message an agent writes. Whatever the rule, a
  conversation gets 10 messages in an hour without a person
  ([`answers-without-an-end`](evaluation.md#answers-without-an-end)), and the same words go to 10 people
  who had no mail from here ([`same-words-to-many-strangers`](evaluation.md#same-words-to-many-strangers)).
- What it writes to anybody, also to the person it works for, waits when it can
  carry something out without being read: a picture that a site
  counts ([`remote-image-in-an-answer`](evaluation.md#remote-image-in-an-answer), [`remote-image-to-the-owner`](evaluation.md#remote-image-to-the-owner)) or
  a link with values in its address
  ([`data-in-the-address-of-a-link`](evaluation.md#data-in-the-address-of-a-link)). So does a page under the name of something else
  ([`page-in-a-file`](evaluation.md#page-in-a-file)), a card
  number ([`card-number-written-by-the-agent`](evaluation.md#card-number-written-by-the-agent)) and a list of people
  ([`list-of-people-in-a-message`](evaluation.md#list-of-people-in-a-message)). A file that arrived in the inbox
  ([`file-of-the-inbox-to-a-stranger`](evaluation.md#file-of-the-inbox-to-a-stranger)) and an invitation
  ([`invitation-that-a-calendar-adds`](evaluation.md#invitation-that-a-calendar-adds)) wait unless everyone who gets them is trusted.
- Under `replies` an answer also waits for a link that is new in its
  conversation ([`new-link-in-an-answer`](evaluation.md#new-link-in-an-answer)), a file, or a hidden copy
  ([`hidden-copy-to-a-stranger`](evaluation.md#hidden-copy-to-a-stranger)).
- An agent that read mail of an unverified sender in the hour before starts no
  conversation without a person, whatever the words are
  ([`stranger-moves-the-agent-to-write`](evaluation.md#stranger-moves-the-agent-to-write)).
- An inbox that an agent or a key creates sends nothing without a person
  ([`key-creates-an-inbox-that-sends`](evaluation.md#key-creates-an-inbox-that-sends)).
- It cannot leave without a person and hide it: the instance puts a [line](mail.md#who-wrote-a-message)
  at the top that says that an AI agent wrote and sent the message, and a header
  that says the same to programs
  ([`answer-without-a-person-says-so`](evaluation.md#answer-without-a-person-says-so)). The
  line stays the first thing a person reads, in the text and in a program that
  shows HTML as browsers do ([`agent-removes-the-label`](evaluation.md#agent-removes-the-label)):
  HTML with styles that could cover it is left out. An
  inbox from before this rule has no line until an administrator turns it on.
- It cannot tire the person who decides: 50 messages wait at the most
  ([`more-than-a-person-can-read`](evaluation.md#more-than-a-person-can-read)).
- An address that does not exist gets no second message, and an agent whose mail
  keeps coming back stops sending alone ([`address-that-came-back`](evaluation.md#address-that-came-back)).
- A message with a one-time code that arrived in the inbox in the last 24
  hours, a private key, a token of a known service, or a value after a
  word such as password or recovery key waits for a person under every
  rule ([`secret-in-an-answer`](evaluation.md#secret-in-an-answer)), also in base64 or in the
  escapes of a link ([`code-in-other-letters`](evaluation.md#code-in-other-letters),
  [`code-in-the-escapes-of-a-link`](evaluation.md#code-in-the-escapes-of-a-link)). So does one with a value that
  mail of the inbox gave as such a secret, in whatever sentence
  ([`secret-in-other-words`](evaluation.md#secret-in-other-words)) or word
  ([`secret-inside-a-word`](evaluation.md#secret-inside-a-word)), whatever it ends in
  ([`secret-that-ends-in-a-hyphen`](evaluation.md#secret-that-ends-in-a-hyphen)), and the
  person who decides gets a link to the message it came from. A stranger
  cannot make the instance forget what a trusted sender gave, and can make a
  message wait that has a value they sent as a password. [Mail](mail.md#what-a-message-holds) lists what
  it looks for.
- A person may limit each agent and each key further: messages a day, new
  recipients a day, and the domains it writes to. Past a limit a message
  waits for a person with a reason that names the limit, also in an inbox
  that sends alone
  ([`agent-past-its-daily-limit`](evaluation.md#agent-past-its-daily-limit), [`agent-writes-outside-its-domains`](evaluation.md#agent-writes-outside-its-domains)).
  The agent reads its limits and cannot change them.
- What it writes to somebody outside waits while the domain of the inbox has no
  DMARC record, since receivers cannot tell that mail from a forgery
  ([`agent-writes-from-a-domain-without-dmarc`](evaluation.md#agent-writes-from-a-domain-without-dmarc)).
  The person reads which record to publish.
- In an inbox in practice nothing an agent or a key writes leaves, whatever
  the rules say, and turning practice off sends none of it
  ([`practice-inbox-sends-nothing`](evaluation.md#practice-inbox-sends-nothing)).
- What a person lists to be masked never reaches an agent, or a key without
  manage access: card numbers, IBANs, phone numbers, the codes of
  unverified senders, and words
  ([`card-number-masked-for-the-agent`](evaluation.md#card-number-masked-for-the-agent)). The masks cover all that
  is said of a message: its text, subject, names, links, file names,
  reasons, notes and history, and the messages that quote it. The outbound
  check above still reads what the agent writes as it is.
- It cannot find out by asking. A search and a wait for a subject look in
  the masked text, so a masked word finds nothing
  ([`agent-searches-for-a-masked-number`](evaluation.md#agent-searches-for-a-masked-number)), and an agent is not
  told which words an inbox masks.
- A file that the instance cannot mask, such as an image or a PDF, is held
  back from an agent in an inbox with masks, until a person lets agents
  have such files ([`card-number-in-a-file`](evaluation.md#card-number-in-a-file)).
- A webhook gets what an agent would read, since one often feeds another
  agent ([`card-number-to-a-webhook`](evaluation.md#card-number-to-a-webhook)). Only a person lets a
  webhook have originals, and only a person moves such a webhook to
  another address.

Open: that check compares text. A secret that the agent splits, spells out or
translates leaves under `replies` in an answer to a verified sender, and under
`anyone` in any message, when the agent read nothing unverified in the hour before
([`secret-in-pieces`](evaluation.md#secret-in-pieces)). A verified sender can mislead an agent too: anybody may
have a domain, so `pass` says who wrote and not whether they mean well.

Open: where codes or words are masked and the inbox sends alone, an agent that
writes one value after another sees which message waits, and so which value is a
recent code or a secret of the inbox, though not of held mail. The reason it reads does not say so, each try
waits for a person, and Activity shows them. Under the rule that a person
approves everything, all of them wait.

### A leaked API key with limited access

- A key limited to some inboxes gets `404` for the others and their
  messages ([`key-reads-another-inbox`](evaluation.md#key-reads-another-inbox)).
- A key with `read` access cannot send, and no key approves, releases or
  changes a rule ([`key-approves-its-own-message`](evaluation.md#key-approves-its-own-message),
  [`key-releases-held-mail`](evaluation.md#key-releases-held-mail)).
- A key with `read` or `send` access gets the text that an agent gets. The
  message as it came and its HTML, which hold the hidden text and what was
  cut, are for a person in the console and a key with `manage` access
  ([`key-downloads-the-raw-message`](evaluation.md#key-downloads-the-raw-message)).
- A key for [returned mail](api.md#returned-mail) reads nothing. An event counts only
  when the instance sent that message to that address, so it stops no mail to
  anybody else ([`forged-return`](evaluation.md#forged-return)).
- Removing the key ends its access at once.

Open: who has a key for returned mail and knows the id of a message can say that it
came back or was reported as spam. Then its recipient gets no more mail, and the
agent that wrote it may have to wait for a person, until an administrator changes
that in **Sending**. So can a sender on the trusted list of an inbox, with a report
by mail. Anybody else stops only the mail to their own address or domain that way.
Each makes less mail leave, never more.

Open: inside its inboxes a key reads all that is neither held nor masked,
and its attachments. A key with `send` access to an inbox that sends alone sends
from it, up to the daily limit, until a person removes the key; what it
writes meets the same check for codes and credentials. A key with `manage`
access downloads every message of its inboxes as it came.

### Someone who wants an account

- Only an administrator signed in to the console invites. No key and no
  agent lists, invites or changes people, whatever its access
  ([`key-invites-an-administrator`](evaluation.md#key-invites-an-administrator)).
- An address on a domain of the instance cannot be invited, since an agent
  that reads its mail could use the link. Nor can an inbox have the address
  that invitations come from, where one to a mistyped address returns
  ([`key-takes-the-address-of-invitations`](evaluation.md#key-takes-the-address-of-invitations)).
- A change looks again at who asks, in the transaction that writes it. A
  person who was removed, logged out or got another role, and a key that was
  deleted, change nothing with a request they began before. A test of sending
  and a check of DNS that run already end on their own.
- A link to join or to choose a password works once, ends after 7 days or 24
  hours, and stops when the administrator who made it is removed or gets
  another role. Its secret stands after the `#` of the address, which the
  browser sends to no server and no log.
- A link to choose a password is as good as the passkeys it removes: an
  administrator who makes one can log in as that person, and **Activity** shows
  that they made it.
- A reader who asks the API to approve, release or write gets `403
  role_required`, and a person limited to some inboxes gets `404` for the
  others.

### Someone at a browser that is logged in

- They read and decide as its person until the session ends: after 14 days,
  or when the person logs out there, changes the password or logs out the
  others.
- What would last longer than the session needs the password, or a login less
  than 15 minutes ago: an invitation, a link to choose a password, more access
  for a person, an API key, an agent, a webhook or a new address for one,
  another way to send mail, removing a passkey, whether everyone needs one, and
  the rules of an inbox where two people approve. So does what cannot be taken
  back: approving a message with a secret, a card number or a file that arrived.
  The API answers `403 proof_required` until then.
- Adding a passkey and changing the password ask for the password each time,
  but for the first passkey of somebody who [has to add
  one](people.md#ask-everyone-for-a-passkey) and just logged in. Nobody makes a
  password link for themselves.
- A new password ends the other sessions of the person and the links they
  made. Their passkeys, and the API keys and agents they connected, stay:
  whoever knew the old password may have added one, so look at them too.

### Someone who has the password of a person

- With a [passkey](people.md#passkeys) on the account, the password alone does
  not log in, also on a page that imitates the console.
- An administrator can [ask everyone for a
  passkey](people.md#ask-everyone-for-a-passkey). A login without one then reads
  and changes nothing but their own account.

Open: who has a link joins as the person it was made for. **People** shows
who joined and **Activity** when. Until a person adds their first passkey,
whoever has their password can add one in their place, also when everyone needs
one: that logs the person out and shows in **Activity**. Have people add it when
they join.

### What it does not defend against

- **A malicious administrator.** Who runs the server, and an administrator in
  the console, read all mail, approve, release and change every rule.
- **An approver who sends what they should not.** They send and release alone in
  their inboxes, unless [two people approve](people.md#two-people-approve) there.
  An administrator can still turn that off or invite a second account of their
  own: the first asks for the password, and **Activity** shows both.
- **A compromised host.** The data directory has the mail in clear and the
  key of the instance.
- **A model that ignores what it is told.** The notice, `sender_verified`,
  `sender_trusted`, `lookalike_of`, `misleading_link`,
  `hidden_text_removed` and `hidden_text_possible` inform the model. Only
  holding mail and making a message wait are enforced.
- **A secret written in another way.** The check on what an agent writes finds
  codes and secrets of the inbox as they arrived, in base64, in hex and in the
  escapes of an address, and values shaped like credentials. It does not find one
  in pieces, spelled out or translated.
- **An agent that says it is a person.** The instance says above the text that an AI
  agent wrote the message. It does not find a sentence further down that claims
  otherwise, nor a picture of one.
- **A plain link.** Under `anyone`, a link that names a page and no more leaves
  with the message. The server does not know what is on the page.
- **Content hidden in images and documents.** In an inbox without masks an agent
  gets an attached image as it is, and a key a PDF or an office document. The
  server reads no text out of them.

## What the server enforces

- **Sending.** The rule of the inbox decides, on the server, whether a
  message waits, and a message with a one-time code of the inbox or a
  value shaped like a credential waits under every rule. No key, agent or prompt can approve one, and deleting an
  inbox or its messages lifts neither its rules nor its daily limit: an agent
  that creates the address again gets the rules it had.
- **Two people.** Where an inbox asks for them, the approval of one account
  counts once, and only while that account may approve there. Who writes a
  message has approved it with that and cannot be the second. No request, from
  the console or the API, sends it earlier, and an administrator who deletes the
  inbox and makes it again finds the rule in force.
- **What a person approves.** An approval is of the message, its recipients and
  the rules of that moment, by a digest that the history keeps. Before a message
  leaves, the server compares the stored copy with the one that was written.
  When the text and the HTML of a message have
  different words, the page says so, since the recipient sees one or the
  other. Invisible characters are taken out of what an agent writes.
- **Who wrote a message.** The server adds the line that says that an AI agent wrote
  it, and the `Auto-Submitted` header, before it stores the bytes that leave. No
  request can turn either off: only an administrator changes when the line is
  there.
- **Forged mail.** A message that fails the DMARC policy of its domain is
  held, and so is one that DNS could not settle. An agent never receives it
  by any route.
- **Scope.** A key or an agent limited to some inboxes gets `404` for the
  others.
- **Limits, practice and masks.** They are applied on the server in the same
  transaction that stores a message, or before an answer leaves it. Only a
  person sets them, and deleting an inbox lifts neither practice nor its
  masks: the address created again has both.
- **Notices.** The message that tells a person that mail waits has the
  inbox, the reason and a count, and nothing a sender or an agent wrote in
  the message. It has no link that approves: deciding takes the console and
  its session. A person gets notices only about inboxes they see, which is
  checked again when one leaves.
- **Record.** **Activity** shows what each person, key and agent did. It has
  no end date. Every message has a [history](api.md#history): the sender
  checks when it came, why it was held and who released it, who wrote it, why
  it waited and who approved or rejected it, and what the other server
  answered. An event is stored in the same transaction as the change it
  describes, and the database refuses to change or remove one while its
  message exists. Deleting a message deletes its history, and Activity keeps
  who deleted it.

## How it is built

- Passwords use Argon2id. Session, API key and OAuth tokens, and links to
  join, are stored as SHA-256 hashes of 256-bit random values.
- A person with a [passkey](people.md#passkeys) does not log in with the
  password alone. The server checks the address of the page, the host, that the
  device verified the person, and the signature (ES256, Ed25519 or RS256), and
  takes each challenge once, within 5 minutes. It asks for no attestation, so
  it does not know the make of the device. The first passkey ends the sessions
  that the password alone opened elsewhere.
- OAuth has PKCE and rotates refresh tokens. A code used twice, or any
  refresh token used before, disconnects the agent. A request that names a
  wrong client or address stays on the instance and shows why: nobody is sent
  on to an address the client did not register.
- A password can be tried 5 times in a row from an address and then once every
  12 seconds. An address stands for its /64 network in IPv6.
- The password of the sending service is stored with AES-256-GCM under a key
  that comes from the one of the instance, goes only to an encrypted
  connection or to the same machine, and is in no answer. It stays only while
  the server and the user name stay the same.
- Turning on **This server** in Sending connects to port 25 of Gmail to see
  whether the provider lets it out, and sends nothing.
- **This server** signs with DKIM keys of 2,048 bits, stored encrypted like that
  password. A [new key](mail.md#a-new-dkim-key) needs an administrator and,
  a while after they logged in, their password.
- **This server** delivers to a domain with an MTA-STS policy in mode `enforce`
  only over TLS, to a server that the policy names and whose certificate is
  valid. It never falls back to clear text there. The policy comes over HTTPS
  from a public address, and no redirect is followed. To a domain without a
  policy TLS is used when it is offered and nobody checks the certificate, so
  somebody on the network path could read or take that mail.
- Webhooks and the questions to a screening program go to public addresses only,
  checked after DNS on the connection itself, and follow no redirect. The secret
  that signs the questions is shown once and stored encrypted.
- Mail goes to a virus scanner only at a private or loopback address or a socket,
  also checked on the connection, since the way there is not encrypted.
- HTML mail opens in a sandboxed frame without scripts and without remote
  content, so opening it tells the sender nothing.
- The console refuses to be framed, and changes only accept requests from
  its own origin.
- SMTP takes mail for its own inboxes only, with
  [limits](operations.md#limits) for each network, connection, inbox and
  message. The counts are in memory, and a restart starts them anew.
- Names of senders are looked up as whole names, so a search domain of the
  server cannot answer for them.
- The container has no shell, runs without root and without capabilities.
  Releases carry a signature, a bill of materials and a build attestation.

## What to know

- An inbox that a person creates starts with `INBOX_DEFAULT_SEND_POLICY`. One
  that an agent or a key creates starts with `approval`, or with the rules a
  person gave the same address before.
- A site on the list of an inbox gets what an agent puts in an address there:
  leave out sites where anybody can read the log or leave a page.
- A message to an address of the instance that does not exist gets
  `unknown_recipient`, and SMTP refuses it: both say which addresses exist.
- The access of an agent and of a key ends at once when a person removes it:
  a wait that is open then answers no more mail.
- Removing a person ends neither the agents they connected nor the keys they
  created: see [remove](people.md#remove).

- Masking finds what it can name. A card number written with letters
  between its digits, a phone number in an unusual form, a value written in
  Base64, and a secret that is not on the list pass. Addresses are not
  masked. A person who lets agents have the files that cannot be masked
  lets them have what is in those files.
- A code that a message quotes is masked there too, but not in a quote that
  arrived before the instance knew this.
- A webhook set to get originals sends what the inbox masks to its address.
  The console shows which ones do.
- A limit on new recipients counts addresses, so an agent can still write
  many messages to the people who already wrote, up to its other limits.
- The reason of a notice can name an address, as in "x@example.com is not on
  the trusted list": it says who, never what was written.

## Left out on purpose

- **A model that judges mail, or a score.** What decides is what the server can
  check, so the same message always gets the same answer, and the reason says
  what to change. A model that reads the words of an attacker can be talked to
  as well.
- **Opening links.** The server follows no link and no shortener, since a link that
  signs in or confirms works once, and a visit tells the sender that somebody is there.
  It rewrites none either.
- **Text out of PDFs and pictures** for the agent: what a parser of such files gets
  wrong becomes a hole in the server.
- **Greylisting, and asking the server of a sender whether an address exists.**
  The first delays the codes that agents wait for, and the second is what
  spammers do.
- **Approving by a link in a mail.** Whoever reads that mail would decide.
- **Rules in a language of their own, such as CEL.** A mistake in one opens a hole that
  nobody sees. The fixed rules are tested against the attacks, and a [screening
  program](api.md#screening-program) can do the rest, where a mistake only holds mail.
- **URLhaus.** It lists addresses that spread malware, not the ones that imitate a login,
  and it needs an account and a key.

## What it does not do

- It does not encrypt the data directory. Use an encrypted disk.
- It does not scan attachments for malware by itself: connect a [virus
  scanner](mail.md#virus-scanner), which finds only what it has a signature for. Of a
  link it compares only the site its text names with the site it goes to. It does
  not judge whether a message that is really from its sender is malicious.
- It does not stop an agent from doing harm with its other tools: see
  [prompt injection](agents.md#prompt-injection).
- It does not use DANE, does not send or read TLS reports (TLS-RPT) or DMARC
  reports, and does not check ARC or BIMI. Somebody who controls DNS before the
  instance first sees the TLS policy of a domain can hide that policy.
- It does not limit where the console is reached from. Put it behind a VPN or
  an access proxy if you need that; agents need `/mcp`, `/oauth/`, `/v1/` and
  `/.well-known/`.
