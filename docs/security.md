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
