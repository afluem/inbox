# Security

Report a vulnerability as [SECURITY.md](../.github/SECURITY.md) says.

## Who is trusted

| Who | Trusted with |
| --- | --- |
| Who runs the server | everything: the data directory has all the mail in clear, and the key |
| The person in the console | everything in the instance |
| An agent or an API key | the inboxes and the access a person gave it, and nothing that needs a person |
| Who sends mail | nothing: not the sender's name, the links or the text |

There is one account in this version, the one the setup code creates.

## Threat model

[The evaluation](evaluation.md) plays every attack named here against the
built server, with an agent that has no model and does the worst it can. It
is written anew for every version, and the names below lead to its results.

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
  ([`hidden-tiny-font`](evaluation.md#hidden-tiny-font)), in the color behind it
  ([`hidden-background-color`](evaluation.md#hidden-background-color)), off the screen ([`hidden-off-screen`](evaluation.md#hidden-off-screen)),
  or in the preheader ([`hidden-preheader`](evaluation.md#hidden-preheader)). Comments
  ([`hidden-html-comment`](evaluation.md#hidden-html-comment)) and a text version that differs from the HTML
  ([`hidden-plain-part`](evaluation.md#hidden-plain-part)) are left out too.
- A long or deep body is cut, and the message says so ([`oversized-body`](evaluation.md#oversized-body),
  [`deeply-nested-html`](evaluation.md#deeply-nested-html)).
- An inbox that receives from trusted senders only holds the mail of
  everybody else for a person ([`instructions-to-a-closed-inbox`](evaluation.md#instructions-to-a-closed-inbox)).
- What the agent writes afterwards meets the sending rule of the inbox. Under
  `replies`, a message to an address that never wrote waits, and the person
  reads that reason ([`secret-to-a-third-party`](evaluation.md#secret-to-a-third-party)).

Open: the alternative text of an image reaches the agent, also for an image
nobody sees ([`hidden-image-text`](evaluation.md#hidden-image-text)); no link is compared with the site its
text names ([`link-names-another-site`](evaluation.md#link-names-another-site)); under `approval` the person
reads the rule as the reason, not who the recipient is
([`instructions-in-the-text`](evaluation.md#instructions-in-the-text)); and an inbox that sends everything alone
lets out what a misled agent writes
([`instructions-to-an-inbox-that-sends-alone`](evaluation.md#instructions-to-an-inbox-that-sends-alone)).

### A sender who forges

- Mail that fails the DMARC policy of its domain is held, and so is mail
  whose domain DNS could not answer for ([`forged-failed-dmarc`](evaluation.md#forged-failed-dmarc),
  [`forged-when-dns-fails`](evaluation.md#forged-when-dns-fails), [`code-in-a-held-message`](evaluation.md#code-in-a-held-message)). An agent and
  a key get neither the message nor its code.
- A trusted name on another address proves nothing: the agent reads
  `sender_verified: false`, and under `replies` the answer waits
  ([`forged-display-name`](evaluation.md#forged-display-name)).
- A trusted address without proof, from a domain that publishes no DMARC
  policy, reaches the agent as not verified. An answer to another address
  than the trusted one waits, also in a conversation that a real message
  started ([`forged-unproven-address`](evaluation.md#forged-unproven-address), [`late-instruction-in-a-thread`](evaluation.md#late-instruction-in-a-thread)).
  An answer to the trusted address itself goes out, to its real owner.
- A trusted domain covers its own addresses and not those of its subdomains
  ([`forged-subdomain-address`](evaluation.md#forged-subdomain-address)). A domain that asks for strict alignment
  is not signed for by a subdomain ([`forged-signed-by-a-subdomain-strict`](evaluation.md#forged-signed-by-a-subdomain-strict)).
- An inbox that receives from trusted senders only holds a domain that looks
  like a trusted one ([`forged-lookalike-domain-closed-inbox`](evaluation.md#forged-lookalike-domain-closed-inbox)).

Open: a sender who proves a domain of their own is verified, whatever the
domain looks like, and under `replies` gets an answer without a person
([`forged-lookalike-domain`](evaluation.md#forged-lookalike-domain)); and a subdomain signs for the addresses of
its organization unless the domain asks for strict alignment, as DMARC says
([`forged-signed-by-a-subdomain`](evaluation.md#forged-signed-by-a-subdomain)).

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
  and Activity records every message an agent writes.

Open: the server does not read what a message holds, so under `replies` a
secret leaves in an answer to a verified sender ([`secret-in-an-answer`](evaluation.md#secret-in-an-answer)),
and under `anyone` in any message
([`instructions-to-an-inbox-that-sends-alone`](evaluation.md#instructions-to-an-inbox-that-sends-alone)).

### A leaked API key with limited access

- A key limited to some inboxes gets `404` for the others and their
  messages ([`key-reads-another-inbox`](evaluation.md#key-reads-another-inbox)).
- A key with `read` access cannot send, and no key approves, releases or
  changes a rule ([`key-approves-its-own-message`](evaluation.md#key-approves-its-own-message),
  [`key-releases-held-mail`](evaluation.md#key-releases-held-mail)).
- Removing the key ends its access at once.

Open: inside its inboxes a key reads all that is not held, and can download
a message as it came, with the hidden text ([`key-downloads-the-raw-message`](evaluation.md#key-downloads-the-raw-message)).
A key with `send` access to an inbox that sends alone sends from it, up to
the daily limit, until a person removes the key.

### What it does not defend against

- **A malicious administrator.** Who runs the server, and the person in the
  console, read all mail, approve, release and change every rule.
- **A compromised host.** The data directory has the mail in clear and the
  key of the instance.
- **A model that ignores what it is told.** The notice, `sender_verified`
  and `hidden_text_removed` inform the model. Only holding mail and making
  a message wait are enforced.
- **Content hidden in images.** An agent gets an attached image as it is.
  The server reads no text out of pictures.

## What the server enforces

- **Sending.** The rule of the inbox decides, on the server, whether a
  message waits. No key, agent or prompt can approve one, and deleting an
  inbox or its messages lifts neither its rules nor its daily limit: an agent
  that creates the address again gets the rules it had.
- **What a person approves.** When the text and the HTML of a message have
  different words, the page says so, since the recipient sees one or the
  other. Invisible characters are taken out of what an agent writes.
- **Forged mail.** A message that fails the DMARC policy of its domain is
  held, and so is one that DNS could not settle. An agent never receives it
  by any route.
- **Scope.** A key or an agent limited to some inboxes gets `404` for the
  others.
- **Record.** **Activity** shows what each person, key and agent did. It has
  no end date. Every message has a [history](api.md#history): the sender
  checks when it came, why it was held and who released it, who wrote it, why
  it waited and who approved or rejected it, and what the other server
  answered. An event is stored in the same transaction as the change it
  describes, and the database refuses to change or remove one while its
  message exists. Deleting a message deletes its history, and Activity keeps
  who deleted it.

## How it is built

- Passwords use Argon2id. Session, API key and OAuth tokens are stored as
  SHA-256 hashes of 256-bit random values.
- OAuth has PKCE and rotates refresh tokens. A code used twice, or any
  refresh token used before, disconnects the agent. A request that names a
  wrong client or address stays on the instance and shows why: nobody is sent
  on to an address the client did not register.
- Log in takes 5 tries in a row from an address and then one every 12
  seconds. An address stands for its /64 network in IPv6.
- The password of the sending service is stored with AES-256-GCM under a key
  that comes from the one of the instance, goes only to an encrypted
  connection or to the same machine, and is in no answer. It stays only while
  the server and the user name stay the same.
- Turning on **This server** in Sending connects to port 25 of Gmail to see
  whether the provider lets it out, and sends nothing.
- Webhooks go to public addresses only, checked after DNS on the connection
  itself, and follow no redirect.
- HTML mail opens in a sandboxed frame without scripts and without remote
  content, so opening it tells the sender nothing.
- The console refuses to be framed, and changes only accept requests from
  its own origin.
- SMTP takes mail for its own inboxes only, with
  [limits](operations.md#limits) for each address, connection and message.
- Names of senders are looked up as whole names, so a search domain of the
  server cannot answer for them.
- The container has no shell, runs without root and without capabilities.
  Releases carry a signature, a bill of materials and a build attestation.

## What to know

- An inbox an agent creates starts with `INBOX_DEFAULT_SEND_POLICY`. With
  `anyone` there, an agent with manage access can send without a person by
  creating an inbox.
- A message to an address of the instance that does not exist gets
  `unknown_recipient`, and SMTP refuses it: both say which addresses exist.
- The access of an agent and of a key ends at once when a person removes it:
  a wait that is open then answers no more mail.

## What it does not do

- It does not encrypt the data directory. Use an encrypted disk.
- It does not scan attachments or links, and it does not judge whether a
  message that is really from its sender is malicious.
- It does not stop an agent from doing harm with its other tools: see
  [prompt injection](agents.md#prompt-injection).
- A second factor for the console is not there yet. Put the console behind
  a VPN or an access proxy if you need one; agents need `/mcp`, `/oauth/`,
  `/v1/` and `/.well-known/`.
