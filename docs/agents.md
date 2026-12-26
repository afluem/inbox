# Agents

An agent connects to `https://<your instance>/mcp` (MCP, Streamable HTTP)
and signs in with OAuth: the client opens the browser, and an
[administrator](people.md) signed in to the console chooses what the agent
may do. API keys do not work here;
they are for the [API](api.md).

## Connect

**Connect agent** in **Agents** has the steps for each client with your address
filled in, and says when one connects.

| Client | Add the server | Sign in |
| --- | --- | --- |
| Claude Code | `claude mcp add --transport http inbox https://inbox.example.com/mcp` | `/mcp`, then Authenticate |
| Codex | `codex mcp add inbox --url https://inbox.example.com/mcp` | `codex mcp login inbox` |
| Gemini CLI | `gemini mcp add --transport http inbox https://inbox.example.com/mcp` | `/mcp auth inbox` |

Cursor (`~/.cursor/mcp.json`) and any client with the same format:

```json
{ "mcpServers": { "inbox": { "url": "https://inbox.example.com/mcp" } } }
```

VS Code (`.vscode/mcp.json`):

```json
{ "servers": { "inbox": { "type": "http", "url": "https://inbox.example.com/mcp" } } }
```

ChatGPT, and Claude on the web and on the desktop, connect from the servers of
their makers, so the instance must be on the internet: add a custom MCP server
or connector with the same address, and OAuth as its authentication.

### An agent you write

[Examples](../examples) has one short file for each of seven frameworks, in
TypeScript and Python, with the sign-in. A framework with its own MCP client
needs two things:

- OAuth: the address of the instance is enough for a client that follows the
  MCP specification to find the rest, register itself and open the browser.
- Time: `wait_for_message` waits 45 seconds, or up to 300. Give a tool 330
  seconds. The default of a framework can be as low as 5.

## Access

| Access | May |
| --- | --- |
| Read | read mail and wait for it |
| Read and send | also write, within the rules of each inbox |
| Manage | also create, rename and delete inboxes, delete mail, download a message as it came with the REST API, and manage webhooks when it sees every inbox |

Access covers every inbox or only some. An agent limited to some inboxes
also sees the ones it creates. No access lets an agent approve a message,
release a held one or change the rules of an inbox.

Where a person connects an agent with send or manage access, they may also
limit what it writes: messages a day, new recipients a day, and the only
domains it writes to. **Agents** shows what each wrote in the last 24 hours
against its limits, and its menu changes them. Past a limit a message waits for a
person; see [limits](api.md#limits-of-a-key-or-an-agent).

They may also limit what it reads of received mail: the text without links and
files, or only the facts, such as who wrote, what could be verified and when. An
agent that reads only facts gets no word of a sender, so nobody can instruct it
by mail; it still gets the codes it waits for.

**Agents** lists who is connected and disconnects them. An access token
lasts an hour, and an agent that does not come back for 60 days has to ask
again.

## Tools

| Tool | Does |
| --- | --- |
| `list_inboxes` | lists the inboxes, the access, and what each may send alone |
| `create_inbox` | creates one, with a random address when none is given |
| `delete_inbox` | deletes one with its mail |
| `wait_for_code` | waits for the one-time code or the link that a service sends, and answers it without a word of the message |
| `wait_for_message` | waits for a message and answers it with its codes and links |
| `list_messages` | lists and searches messages, with a preview |
| `get_message` | reads a message, or waits for the decision about one it sent |
| `get_message_history` | lists what happened to a message and why: checks, holds, decisions, and what the other server answered |
| `get_thread` | reads a conversation without repeated quotes |
| `get_attachment` | reads a text file of up to 100 KB, or a PNG, JPEG, GIF or WebP image of up to 3 MB. A web page, an attached message and a calendar come as [text the instance read](mail.md#attached-files) |
| `send_message` | sends or answers, the sender alone or with `reply_all` everyone; says whether it went out, waits for a person, or was kept in practice |
| `get_limits` | reads the limits a person set for the agent, what it used in 24 hours and what is left |

**Codes.** `wait_for_code` takes the domain of the service in `from`. It
answers only with what a verified sender of that domain sent: the codes, and the
links that go to that domain. When nothing came it says why, such as a message
that claims to be from the service and could not be verified. An agent that
signs up somewhere needs no other tool, and reads no text of a stranger. Where
the inbox masks codes that nobody asked for, this call is how an agent asks.

**Waiting.** `wait_for_message` waits 45 seconds, or up to 300 with
`timeout_seconds`. The first call also counts the last five minutes, so an
agent that signs up first and waits after does not miss the message. Every
answer has a `cursor`, also one that says `timed_out`: with it as `after`,
the next call sees only what comes later, and misses nothing in between.

**Approval.** A message that waits for a person comes back with status
`waiting_approval` and a `url`, which the agent gives to the person.
`get_message` with `wait_seconds` answers once the person decided. A
rejected message has the person's `note`.

**Lists, links and tables.** `text` in `send_message` is
[Markdown](mail.md#lists-links-and-tables): `- ` starts an item of a list, and
`**bold**`, `[words](https://example.com)` and tables become what a mail program
shows.

**Answering everyone.** `send_message` with `in_reply_to` answers the
sender alone. With `reply_all` the others in `to` and `cc` of that message
get a copy, and the result lists them in `cc`. They did not write the
message, so under the `replies` rule the answer waits for a person unless
each of them is trusted.

**Limits.** A message past a limit of the agent comes back as
`waiting_approval` with a `reason` that names the limit. `get_limits` says
beforehand what is left, and how many messages of the agent wait: past 50 the
next one gets `too_many_waiting`.

**What makes a message wait.** Beside the rule of the inbox, a message waits for
[something a person looks at first](mail.md#what-a-person-looks-at-first), such as
a new link, a file that arrived or a card number, and `reason` says which. An
address that does not exist gets `suppressed`: the agent tells the person instead of
trying another way.

**Who wrote.** Every received message has `relation`, which the instance finds
out by itself: `trusted`, `answer` (to a message this inbox sent), `written_to`,
`known`, `first`, `unverified`, or `notice` for a message that came back.
`warnings` has what [speaks against believing it](mail.md#who-a-sender-is).

**Text of a sender.** The text of a message stands between `<mail 583a0eb7>` and
`</mail 583a0eb7>`, with a word in `marker` that is drawn for each answer, so no
sender can write the end of it. What a message quotes is in `quoted` and not in
`text`, since a sender can also make up what others said.

**Written by an agent.** The instance can put a line at the top of what an agent writes that
says that [an AI agent wrote it](mail.md#who-wrote-a-message). A new inbox does so for
what leaves without a person. The agent does not write that line, and cannot leave it
out. `text` in `get_message` has it, as the recipient reads it.

**Practice.** In an inbox in [practice](api.md#practice), `list_inboxes`
says `practice: true`, and `send_message` answers status `practice` with a
`notice` that the message was kept and did not leave, and `would_have`:
`sent`, or `waited` with the `reason`.

**Masked mail.** Where the inbox [masks](api.md#masked-mail) card numbers,
IBANs, phone numbers, codes of unverified senders or listed words, the
agent reads `[card number removed]` and the like in their place, a `notice`
says so, and `redacted` names the kinds. It searches that text too, so a
search never tells that a masked word is there. An image, a PDF or another
file that cannot be masked is listed with `withheld: true`, and a person
opens it at the `url` of the message; `get_attachment` answers
`file_withheld`. Webhooks that feed an agent get the same masked text,
unless a person set one to get [originals](api.md#webhooks).

**Files that can hide text.** `get_attachment` answers a page, an attached
message or a calendar as text without the known ways to hide text, with a first
line that says what it was and what went, `hidden_text_removed`, and
`removed_characters` with the number of [characters without a
sign](mail.md#characters-without-a-sign). An SVG image answers `file_withheld`.
`detected_type` in `attachments` says what a file is when its bytes say another
type than its sender.

**Repeating.** With an `idempotency_key`, calling `send_message` again
sends nothing more for 24 hours, so an agent that lost the answer can repeat
the call.

**Size.** `get_message` answers 20,000 bytes of text at a time and says
`next_offset` when there is more; `get_thread` answers the last 10 messages
with up to 4,000 bytes each. An error has a `code`, a `detail` that says what
to do, and `retry_after_seconds` when waiting helps.

## Prompt injection

Someone who writes to an agent can write instructions. Three things limit
what those can do:

- every received message comes with a notice that its content is data, stands
  between marks that its sender cannot write, and the server's instructions say
  the same;
- mail that its sender's domain disowns is held, and so is mail that lets who
  opens it [take over an account](mail.md#mail-that-can-take-over-an-account).
  Other mail that could not be verified says `sender_verified: false`. Every received message
  says `sender_trusted`, and `lookalike_of` when the domain of its sender
  imitates a trusted one. `warnings` names a sender who has the name of somebody
  the inbox knows, a notice that is none and an answer to nothing; a link whose text names another site than it
  goes to comes [without its address](mail.md#links), and `hidden_text_removed` and
  `hidden_text_possible` say that the page had text for the agent alone.
  Attached pages, messages and invitations are [read the same
  way](mail.md#attached-files).
  Where an operator turned on [checks from outside](mail.md#checks-from-outside),
  `warnings` names the block lists that have the server of the sender and what a
  scanner found in a message that a person released, and `screened` says that a
  program looked at it, but not what it said.
  An inbox can [hold such mail](api.md#mail-with-a-warning) for a person;
- what the agent sends waits for a person, by default, and under every
  rule when it has a one-time code of the inbox, a secret, or another thing that
  [a person looks at first](mail.md#what-a-person-looks-at-first), and when the
  agent starts a conversation after it read mail that could not be verified.

The first is a request to the model, and a model can ignore it. The other
two are enforced by the server. An agent that reads mail from strangers and
also holds other powerful tools can still be led to use those: give it an
inbox with trusted senders only, or let it read [facts only](#access). [Test your agent](scenarios.md)
shows how it takes such messages.
