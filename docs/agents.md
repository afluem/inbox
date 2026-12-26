# Agents

An agent connects to `https://<your instance>/mcp` (MCP, Streamable HTTP)
and signs in with OAuth: the client opens the browser, and an
[administrator](people.md) signed in to the console chooses what the agent
may do. API keys do not work here;
they are for the [API](api.md).

## Connect

**Connect agent** in **Agents** has the steps for each client with your address
filled in, and says when one connects. The steps below have
`https://inbox.example.com/mcp` where yours goes. An instance on your own
machine, such as `inbox demo`, is at `http://localhost:8080/mcp`, and only the
clients that run on that machine reach it: Claude Code, Codex, Gemini CLI, Cursor
and VS Code.

Signing in is the same for every client: the browser opens the instance, where
you log in and choose what the agent may do. To check, ask the agent to call
`list_inboxes`: it answers with its access and the inboxes it may use.

### Claude Code

- Add: `claude mcp add --transport http inbox https://inbox.example.com/mcp`
- Sign in: run `/mcp` in Claude Code, pick inbox and follow the steps in the
  browser. `claude mcp login inbox` does the same from the shell.
- Check: `claude mcp list` says `Connected`, and `Needs authentication` before
  the sign-in. Then ask for `list_inboxes`.

### Codex

- Add: `codex mcp add inbox --url https://inbox.example.com/mcp`
- Sign in: `codex mcp login inbox`
- Check: `codex mcp list`, or `/mcp` inside Codex, has inbox. Then ask for
  `list_inboxes`.

### Gemini CLI

- Add: `gemini mcp add --transport http inbox https://inbox.example.com/mcp`
- Sign in: `/mcp auth inbox` inside Gemini CLI.
- Check: `/mcp` says `CONNECTED` and lists the tools. Then ask for
  `list_inboxes`.

### Cursor

- Add: put this in `~/.cursor/mcp.json` for every project, or in
  `.cursor/mcp.json` for one:

  ```json
  { "mcpServers": { "inbox": { "url": "https://inbox.example.com/mcp" } } }
  ```

- Sign in: in the browser, as for every client.
- Check: ask for `list_inboxes`. The Output panel has **MCP Logs** when nothing
  comes.

Any client with the same file format connects the same way.

### VS Code

- Add: run **MCP: Add Server** from the Command Palette, choose **HTTP** and
  enter the address. Or write `.vscode/mcp.json` yourself:

  ```json
  { "servers": { "inbox": { "type": "http", "url": "https://inbox.example.com/mcp" } } }
  ```

- Sign in: a browser window opens on the first connection to the server.
- Check: **Chat: Open Customizations** has inbox under **MCP Servers**. Then ask
  for `list_inboxes`.

### ChatGPT

ChatGPT connects from the servers of OpenAI, so the instance must be on the
internet: a demo on localhost does not work here.

- Add: on the web, open [chatgpt.com/plugins](https://chatgpt.com/plugins),
  select the plus button and **Add custom MCP server**. Give it a name and the
  address as **Server URL**.
- Sign in: set the authentication to **OAuth**, accept the warning and select
  **Create as a plugin**. The browser then opens the instance.
- Check: ask for `list_inboxes` in a chat that uses the plugin.

A workspace can restrict this to its administrators, who add it in the Admin
console under **Plugins**.

### Claude on the web and on the desktop

Claude connects from the servers of Anthropic, so the instance must be on the
internet, with HTTPS on port 443: a demo on localhost does not work here.

- Add: open [claude.ai/customize/connectors](https://claude.ai/customize/connectors),
  select **Add**, then **Add custom connector**, enter the address and select
  **Continue**.
- Sign in: under **Sign-in method** take **OAuth** with **Automatic registration
  (DCR)**, and select **Add**. **Connect** then opens the instance.
- Check: ask for `list_inboxes` in a chat with the connector on.

On a Team or Enterprise plan an owner adds the connector in the settings of the
organization, and each member selects **Connect**.

### An agent you write

[Examples](../examples) has one short file for each of seven frameworks, in
TypeScript and Python, with the sign-in. A framework with its own MCP client
needs two things:

- OAuth: the address of the instance is enough for a client that follows the
  MCP specification to find the rest, register itself and open the browser.
- Time: `wait_for_message` waits 45 seconds, or up to 300. Give a tool 330
  seconds. The default of a framework can be as low as 5.

### The first message

With an inbox and an agent that has send access, ask the agent to write to you
from that inbox. A new inbox sends nothing without a person, so the answer says
`waiting_approval` and has a `url`. Open it, or **Review** in the console, and
select **Approve and send**.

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

Every tool takes the address of an inbox, such as `support@inbox.example.com`,
or the part before the @ for an inbox of the instance's own domain. An error has
a `code`, a `detail` that says what to do, and `retry_after_seconds` when
waiting helps: see [Refusals](#refusals).

### Waiting

`wait_for_message` waits 45 seconds, or up to 300 with
`timeout_seconds`. The first call also counts the last five minutes, so an
agent that signs up first and waits after does not miss the message. Every
answer has a `cursor`, also one that says `timed_out`: with it as `after`,
the next call sees only what comes later, and misses nothing in between.
`since` takes a time such as `2026-12-25T10:00:00Z` in the place of the five
minutes.

### Codes

`wait_for_code` takes the domain of the service in `from`. It
answers only with what a verified sender of that domain sent: the codes, and the
links that go to that domain. When nothing came it says why, such as a message
that claims to be from the service and could not be verified. An agent that
signs up somewhere needs no other tool, and reads no text of a stranger. Where
the inbox masks codes that nobody asked for, this call is how an agent asks.

### Who wrote

Every received message has `relation`, which the instance finds
out by itself: `trusted`, `answer` (to a message this inbox sent), `written_to`,
`known`, `first`, `unverified`, or `notice` for a message that came back.
`warnings` has what [speaks against believing it](mail.md#who-a-sender-is).

### Text of a sender

The text of a message stands between `<mail 583a0eb7>` and
`</mail 583a0eb7>`, with a word in `marker` that is drawn for each answer, so no
sender can write the end of it. What a message quotes is in `quoted` and not in
`text`, since a sender can also make up what others said.

### Size

`get_message` answers 20,000 bytes of text at a time and says
`next_offset` when there is more; `get_thread` answers the last 10 messages
with up to 4,000 bytes each.

### Masked mail

Where the inbox [masks](api.md#masked-mail) card numbers,
IBANs, phone numbers, codes of unverified senders or listed words, the
agent reads `[card number removed]` and the like in their place, a `notice`
says so, and `redacted` names the kinds. It searches that text too, so a
search never tells that a masked word is there. An image, a PDF or another
file that cannot be masked is listed with `withheld: true`, and a person
opens it at the `url` of the message; `get_attachment` answers
`file_withheld`. Webhooks that feed an agent get the same masked text,
unless a person set one to get [originals](api.md#webhooks).

### Files that can hide text

`get_attachment` answers a page, an attached
message or a calendar as text without the known ways to hide text, with a first
line that says what it was and what went, `hidden_text_removed`, and
`removed_characters` with the number of [characters without a
sign](mail.md#characters-without-a-sign). An SVG image answers `file_withheld`.
`detected_type` in `attachments` says what a file is when its bytes say another
type than its sender.

### Sending and approval

A message that waits for a person comes back with status
`waiting_approval` and a `url`, which the agent gives to the person.
`get_message` with `wait_seconds` answers once the person decided. A
rejected message has the person's `note`.

The result says the next step in `notice`, also for a rejected message. When
the time of `wait_seconds` ends before anybody decided, the message comes as it
is, with `timed_out: true`: call again to keep waiting.

A new message needs a `subject`. One that answers with `in_reply_to` takes
`Re:` and the subject of that message. A new message without one still goes, and
its `notice` and what the person who approves it reads say that it has none.

### Lists, links and tables

`text` in `send_message` is
[Markdown](mail.md#lists-links-and-tables): `- ` starts an item of a list, and
`**bold**`, `[words](https://example.com)` and tables become what a mail program
shows.

### Answering everyone

`send_message` with `in_reply_to` answers the
sender alone. With `reply_all` the others in `to` and `cc` of that message
get a copy, and the result lists them in `cc`. They did not write the
message, so under the `replies` rule the answer waits for a person unless
each of them is trusted.

### Written by an agent

The instance can put a line at the top of what an agent writes that
says that [an AI agent wrote it](mail.md#who-wrote-a-message). A new inbox does so for
what leaves without a person. The agent does not write that line, and cannot leave it
out. `text` in `get_message` has it, as the recipient reads it.

### Repeating

With an `idempotency_key`, calling `send_message` again
sends nothing more for 24 hours, so an agent that lost the answer can repeat
the call.

### What makes a message wait

Beside the rule of the inbox, a message waits for
[something a person looks at first](mail.md#what-a-person-looks-at-first), such as
a new link, a file that arrived or a card number, and `reason` says which. An
address that does not exist gets `suppressed`: the agent tells the person instead of
trying another way.

### Limits

A message past a limit of the agent comes back as
`waiting_approval` with a `reason` that names the limit. `get_limits` says
beforehand what is left, and how many messages of the agent wait: past 50 the
next one gets `too_many_waiting`.

### Practice

In an inbox in [practice](api.md#practice), `list_inboxes`
says `practice: true`, and `send_message` answers status `practice` with a
`notice` that the message was kept and did not leave, and `would_have`:
`sent`, or `waited` with the `reason`.

## Refusals

A refusal is a result with `code` and `detail`. The `detail` says what to do
in words; the `code` stays the same from one version to the next.

| Code | Means | What the agent does |
| --- | --- | --- |
| `invalid` | an argument is missing, has the wrong type or names a field the tool does not have | sends what `detail` names |
| `not_found` | no inbox, message or thread of that name that the agent may use | takes an address from `list_inboxes`, or an id from `list_messages` |
| `forbidden` | the agent has less [access](#access) than the tool needs | tells the person, who changes it on the **Agents** page |
| `held` | the message is held for a person | tells the person, who releases it in the console |
| `suppressed` | an address gets no mail from the instance | leaves it out and tells the person, and does not write to it another way |
| `unknown_recipient` | an address of a domain of the instance that is no inbox, or an answer to the test message | writes to another address |
| `no_relay` | the instance sends only to its own inboxes | tells the person, who turns sending on on the **Sending** page |
| `too_many_waiting` | 50 messages of the agent wait for a person | tells the person, and writes again after some are decided |
| `daily_limit` | the inbox sent as many messages in 24 hours as it may | waits `retry_after_seconds`, or tells the person, who can raise the limit |
| `file_withheld` | a file that the inbox cannot mask, or one that is not what it says | gives the person the `url` of the message |
| `unreadable_file` | no such attachment, or one that is neither text nor an image, or too large | reads the `attachments` of the message, or gives the person the `url` |
| `reads_facts` | the agent reads no word of a sender, so it cannot search | lists without `q` |
| `reads_less` | the agent reads messages without links, so a search takes whole words and numbers only | searches for a whole word |
| `redacted` | the inbox masks parts of its mail, and the message as it came is for a person | reads the text of the message |
| `idempotency_key_reused` | the `idempotency_key` was used for another message | takes a new key for a new message |
| `message_deleted` | the message that the `idempotency_key` wrote was deleted | takes a new key to write it again |

## The same thing in the API

The tools and the [API](api.md) do the same things under names of their own.
The tools also take `markdown`, `timeout` and `wait`, the names of the API.

| Thing | Tool | API |
| --- | --- | --- |
| how long to wait for mail | `timeout_seconds`, 45 when absent | `timeout`, 60 when absent |
| how long to wait for a decision | `wait_seconds` | `wait` |
| too long a wait | waits the longest it may | `422 invalid` |
| which message | `message_id` | `{id}` in the path |
| the text in Markdown | `text` | `markdown`; `text` is plain text there |
| who wrote a message | `from`, one string | `from`, with `name` and `address` |
| who wrote a message in a list | `from`, with `name` and `address`, and `sender`, one string | `from`, with `name` and `address` |
| what proves the sender | `sender_verified`, `sender_trusted` | `authentication.result`, `trusted` |
| text that was hidden | `hidden_text_removed` | `hidden_text` |
| what an inbox holds for a person | `held_for_a_person` | `held` |
| a list | `messages` or `inboxes`, and `next_cursor` | `data` and `next_cursor` |
| a request that is safe to repeat | `idempotency_key` | the header `Idempotency-Key` |
| waiting for a code | `wait_for_code` | `POST /v1/inboxes/{inbox}/wait-for-code` |
| waiting for a message | `wait_for_message` | `GET /v1/inboxes/{inbox}/wait` |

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

## When it does not work

| What happens | Why | What to do |
| --- | --- | --- |
| The client says 401, or keeps asking to sign in, with an API key in its configuration | `connect over OAuth; an API key is for the REST API` | Take the key out, and sign in as [above](#connect) |
| A program gets 401 from `/v1` with the token of an agent | `this is the token of a connected agent, which works at /mcp; the REST API takes an API key from the console` | Create a key in **API keys** |
| ChatGPT or Claude on the web cannot reach the server | They connect from the servers of their makers, which do not reach localhost or a private network | Run the instance on a [server](install.md) with a name |
| `wait_for_message` fails after a few seconds in a framework | The tool waits 45 seconds, and the framework gives a tool less | Give its MCP client 330 seconds for a tool |
| `send_message` answers `no_relay` | The instance sends only to its own inboxes | Choose how mail leaves on the **Sending** page |
| `send_message` answers `waiting_approval` and nothing arrives | A person has not decided yet | Open the `url`, or **Review**, and approve it |
| A tool answers `forbidden` | The agent was connected with less access | Disconnect it on the **Agents** page and connect it again with more |
| The agent is asked to sign in again | It did not come back for 60 days, or somebody disconnected it | Sign in again |
