<img alt="Afluem" src="console/public/icon.svg" width="48" height="48">

# Inbox

<a href="https://afluem.github.io/inbox/">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/console-dark.webp" />
    <img src=".github/console-light.webp" width="1280" alt="The Review page of the console: the messages that wait for a person, and one of them open with the buttons Approve and send, and Reject." />
  </picture>
</a>

The control point for email sent by AI agents, on your own server.

An agent gets an address, waits for a message, reads the code or the link
in it, and answers. A person approves what goes out, and that rule is
enforced by the server, not by the prompt.

- **One binary, one directory.** No database server, no queue, no cloud
  account. It runs on any Linux or macOS machine, or as a container.
- **Any agent.** MCP over OAuth for ChatGPT, Claude, Codex, Cursor, Gemini
  CLI, VS Code and others; a REST API for everything else.
- **Any mail provider.** It receives mail itself on port 25, or takes it
  from another server over HTTP. It sends through Amazon SES, Cloudflare,
  Resend, Postmark, SendGrid, Mailgun, Brevo or any SMTP server, or delivers
  the mail itself.
- **Any cloud.** [Ready configurations](deploy/README.md) for AWS, Google
  Cloud, Azure and Cloudflare, and an installer for any Linux server.
- **Any team.** Administrators, approvers and readers, for every inbox or
  some, with passkeys, and each message says who approved it.
- **Mail is untrusted input.** Mail that its sender's domain disowns, and mail
  that can take over an account, is held before an agent reads it. Text hidden in
  HTML is left out, and an agent can wait for a code without reading the message.

## Try it on your machine

```
docker run --rm --pull always -p 127.0.0.1:8080:8080 ghcr.io/afluem/inbox demo
```

It prints an address and a password. The instance is full of
[sample mail](samples/README.md): support of a shop, hiring, invoices, alerts,
a hotel and more, with drafts to approve and messages to release. Nothing leaves
your machine, and Ctrl-C removes it all.

To connect an agent to it, here Claude Code:

```
claude mcp add --transport http inbox http://localhost:8080/mcp
```

Run `/mcp` in Claude Code, pick inbox and authenticate: the browser opens the
demo, where you log in and choose what the agent may do. Then ask it to answer a
message in `support@inbox.example.com`, and approve what it wrote in **Review**.
**Connect agent**, on the **Agents** page, has the same for the other clients
that run on your machine.

Without Docker, [download the program](docs/install.md#binary) for macOS or
Linux and run `./inbox demo`. `./inbox` alone starts an empty instance that keeps
its mail in `data/`: open the link it prints, create an inbox and choose **Send
test message**. To build it yourself, see
[Contributing](.github/CONTRIBUTING.md).

## Run it on a server

From an empty cloud account, [deploy](deploy/README.md) makes the server and
what surrounds it, here at AWS with Amazon SES:

```
cd deploy/aws
tofu init
tofu apply -var region=eu-west-1 -var hostname=inbox.example.com -var ses=true
```

On a server you have, point a DNS name at it, open ports 25, 80 and 443, and:

```
sudo INBOX_HOSTNAME=inbox.example.com deploy/install.sh
```

It prints the link that creates your account. The one A record is enough to
receive mail at `anything@inbox.example.com`: without an MX record, senders
use the address of the name. The certificate comes from Let's Encrypt.
**Sending** in the console connects the service that sends, and tests it.
[Install](docs/install.md) has the container, a reverse proxy, and servers
whose provider blocks port 25.

## Connect an agent

```
claude mcp add --transport http inbox https://inbox.example.com/mcp
```

The first time, the agent opens the browser and you choose what it may do
and which inboxes it sees. That line is for Claude Code;
[Agents](docs/agents.md) has the other clients and the tools. For an agent you
write, [Examples](examples) has one file for each of the Claude Agent SDK, the
OpenAI Agents SDK, LangChain, the AI SDK, Mastra, Pydantic AI and Google ADK.

## Test your agent

```
./inbox-scenarios run --agent 'python my_agent.py'
```

It puts the agent in 12 situations, such as an impostor who asks for a code or
instructions hidden in an invoice, on a server that sends nothing, and says what
it did wrong. It is in the archive of each release, next to `inbox`.
[Test your agent](docs/scenarios.md) has the details.

## Or call the API

Create a key in **API keys** in the console and `export INBOX_API_KEY=ibx_...`.

```
curl -s -H "Authorization: Bearer $INBOX_API_KEY" -H 'Content-Type: application/json' \
  -d '{"address":"signup"}' https://inbox.example.com/v1/inboxes

curl -s -H "Authorization: Bearer $INBOX_API_KEY" \
  'https://inbox.example.com/v1/inboxes/signup@inbox.example.com/wait?from=example.org&timeout=60'
```

The second call answers as soon as the message arrives, here in part:

```json
{
  "message": {
    "id": "msg_06ha7adah4eapsnqsme7qbts6m",
    "from": { "name": "Example", "address": "no-reply@example.org" },
    "subject": "Your sign-up code",
    "text": "Your verification code is 862783.",
    "codes": ["862783"],
    "links": [{ "url": "https://example.org/verify", "text": "Verify" }],
    "authentication": { "result": "pass", "domain": "example.org", "spf": "pass", "dkim": "pass", "dmarc": "reject" }
  },
  "timed_out": false,
  "cursor": "2a"
}
```

A third call sends, and shows what the server does with what a program writes:

```
curl -s -H "Authorization: Bearer $INBOX_API_KEY" -H 'Content-Type: application/json' \
  -d '{"from":"signup@inbox.example.com","to":["ana@example.org"],"subject":"Hello","text":"Hello"}' \
  https://inbox.example.com/v1/messages
```

```json
{
  "id": "msg_06ha7adah4eapsnqsme7qbts6m",
  "status": "waiting_approval",
  "reason": "This inbox sends only after a person approves",
  "url": "https://inbox.example.com/threads/thr_06ha7adah4ac3wq1t3x0n1v8cm#msg_06ha7adah4eapsnqsme7qbts6m"
}
```

Open the `url` and select **Approve and send**; `GET /v1/messages/{id}?wait=300`
answers when you did.

The clients for [TypeScript](clients/typescript) and [Python](clients/python) have
these calls as methods, go through every message that arrives, and check webhooks.

Every instance serves its own reference at `/openapi.json` and a short guide
for agents at `/llms.txt`.

## Documentation

- [Deploy](deploy/README.md): AWS, Google Cloud, Azure, Cloudflare.
- [Install](docs/install.md): server, container, proxy, no port 25.
- [Mail](docs/mail.md): receiving, held mail, approval, sending, domains.
- [Agents](docs/agents.md): MCP clients, tools, access.
- [Examples](examples): an agent with an inbox in seven frameworks.
- [People](docs/people.md): roles, invitations, passkeys.
- [Test your agent](docs/scenarios.md): 12 situations, and your own.
- [API](docs/api.md): keys, waits, errors, pages, webhooks, and clients for [TypeScript](clients/typescript) and [Python](clients/python).
- [Configuration](docs/configuration.md): every setting.
- [Security](docs/security.md): what it protects against and what it does not.
- [Evaluation](docs/evaluation.md): what the instance did against each attack, written anew for every version.
- [Measurements](docs/measurements.md): how much it removes, misses and stops for nothing, over a corpus of messages.
- [Operations](docs/operations.md): backup, upgrade, size, limits, logs.
- [Compatibility](docs/compatibility.md): what a new version keeps, and what a client has to allow.
- [Contributing](.github/CONTRIBUTING.md)

## What it does not do

It is not a mail client server: there is no IMAP. It does not filter spam
beyond checking who sent a message, and is not for newsletters.

## License

Apache-2.0. Inbox is a project of [Afluem](https://www.afluem.com/), open-source
email infrastructure; the license does not cover its name and mark.
