# API

The reference is `/openapi.json` on your instance (OpenAPI 3.1), and
[openapi.json](../openapi.json) here; it has the webhooks too, so a client
generator covers both directions. The console uses the same API.
[Compatibility](compatibility.md) says what stays as it is from one version to
the next.

The clients for [TypeScript](../clients/typescript) and [Python](../clients/python)
have methods for inboxes, messages, waiting, threads and webhooks, try again what
may pass, and check the signature of a webhook.

```
curl -s -H "Authorization: Bearer $INBOX_API_KEY" https://inbox.example.com/v1/inboxes
```

## Conventions

### Keys

A person creates keys in **API keys**, with the access of an
[agent](agents.md#access), **Hand in mail** or **Report returned mail**, for every
inbox or some. The last two do that one thing and read nothing. The answer of
`POST /v1/keys` has the key once, in `secret`, and the console shows it once. Approving, releasing, rules, keys, domains, agents, people and
activity need a person: a key gets `403 person_required`, and a person whose
[role](people.md) does not reach gets `403 role_required`. A person who
lets somebody in a while after they logged in gets `403 proof_required` until
`POST /v1/account/proof` takes their password or a passkey, and one who has yet to [add a
passkey](people.md#ask-everyone-for-a-passkey) gets `403 add_passkey`. `GET /v1/me` says what a
key may do, with its `limits`, its `usage` in the last 24 hours and what is
`left`.

### Errors

Every error is JSON (RFC 9457) with a `code` for the program and a
`detail` that says what to do:

```json
{ "title": "Not Found", "status": 404, "code": "not_found", "detail": "inbox \"audit\" not found; GET /v1/inboxes lists them" }
```

The document lists every `code`. A request that the document does not allow
answers `422 invalid`, or `415` without `Content-Type: application/json`, and
`errors` names each field. A `429` has `Retry-After` in seconds, also
for the daily limit of an inbox. The API sets no other rate limit on a key.

### Lists

Lists answer `data` and, when there are more, `next_cursor`: pass it as
`cursor`. Messages, threads and activity come newest first, 25 at a time or
up to 100 with `limit`; inboxes come by address, 100 at a time or up to 500.
`GET /v1/threads/{id}` answers the last 50 messages of a thread, oldest
first, and its `next_cursor` leads to the ones before. A thread in a list has
`waiting` while a message in it waits for a person, also when later ones came.
A message in a list that waits or is held has `reason`, the same words as in
the message itself.

`q` searches the subject, the names, the addresses and the text by the start of words:
`q=inv 118` finds "Invoice 2026-118". Every word has to match. For inboxes it
is a part of the address or the name.

### Idempotency

`POST /v1/messages` takes an `Idempotency-Key` header, a value of yours of up to
255 characters, to repeat the request safely: for 24 hours the same key with the
same body answers the first message, with the header `Idempotent-Replayed: true`,
and sends nothing more. With another body it gets `422 idempotency_key_reused`.
If the first message was deleted since, the answer is `409 message_deleted` and
nothing is sent. No other route reads the header.

## Wait for a message

`GET /v1/inboxes/{inbox}/wait` answers when a message arrives, or after
`timeout` seconds (60, at most 300) with `"timed_out": true`. Filter with
`from`, `to` and `subject`, each a part of the value. Without `after` or
`since` it also looks at the last five minutes.

Both answers have a `cursor`. Pass it as `after` to read messages one after
the other: the next wait sees only what came later, and misses nothing that
came between the two calls. The id of a message works as `after` too.

```python
import os, requests

api = requests.Session()
api.headers["Authorization"] = "Bearer " + os.environ["INBOX_API_KEY"]
url = "https://inbox.example.com/v1/inboxes/signup@inbox.example.com/wait"

after = {}
while True:
    response = api.get(url, params={"from": "example.org", **after}, timeout=70)
    response.raise_for_status()
    answer = response.json()
    after = {"after": answer["cursor"]}
    if not answer["timed_out"]:
        print(answer["message"].get("codes"))
```

`watch` of the [clients](#api) is this loop, and goes on while the instance is
away.

### Wait for a code

`POST /v1/inboxes/{inbox}/wait-for-code` with the domain of a service in `from`
answers when that service sends a one-time code or a link, or after `timeout`
seconds:

```json
{ "timed_out": false, "cursor": "2a", "code": { "message_id": "msg_06ha7adah4eapsnqsme7qbts6m", "from": "no-reply@example.org", "relation": "first", "codes": ["482913"], "links": [], "created_at": "2026-12-23T16:08:55.177Z" } }
```

It takes only mail that was verified for that organization, and answers with no
word of it. When `from` names a host such as `login.example.org` and the code
comes from another one under `example.org`, `warnings` has `other_host`: at some
services each customer writes from a host of its own. `links` has the links that go to the same organization, and
`other_links` how many go elsewhere. Without a code, `detail` says what came
instead: nothing, a message that could not be verified, or one that is held.
`after` works as in the other wait, and without it the last five minutes count
too.

The call also tells the instance that somebody asked: in an inbox that masks
[codes nobody asked for](#masked-mail), the codes of that organization are shown
from then on for 30 minutes, and **Activity** has `code.awaited`.

## Send

`POST /v1/messages` with `from`, `to`, `subject` and `text`, or with
`in_reply_to` and `text` to answer a message in its thread. The answer has
the message with its `status`, and a `url` where a person reads it and
approves it.

`html` goes beside `text`. With `markdown` in the place of both, the instance
writes them [from the Markdown](mail.md#lists-links-and-tables), and `formatted`
in the answer says so:

```json
{ "from": "support@inbox.example.com", "to": ["tiago@example.org"], "subject": "Order 4821",
  "markdown": "Your order leaves today:\n\n- **2** lamps\n- 1 cable\n\nYou can [follow it](https://shop.example/orders/4821)." }
```

An answer goes to the `reply_to` of the message, or to its sender, and to
nobody else. With `"reply_all": true` it also goes, as `cc`, to everyone
else that message names in `to` and `cc`, except the inbox itself, also
when it was written with a `+tag`. A `to` of your own replaces the sender,
who then gets a copy, and your `cc` and `bcc` are kept. Every recipient
counts for the [send policy](mail.md#sending): under `replies`, one who did
not write the message and is not trusted makes the answer wait for a person.

Without a `subject`, an answer has `Re: ` and the subject of the message
without the marks of earlier answers in any language (`Re:`, `RE:`, `AW:`,
`RES:`, `Antw:`, `SV:`, `R:`, `Re[2]:`), so they never stack: an answer to
`AW: AW: Offer` is `Re: Offer`, and an answer to no subject is `Re:`.

A message from a domain that [has no DMARC
record](mail.md#the-records-of-a-domain) to somebody outside the instance is
`waiting_approval`, and its `reason` has the record to publish.

The statuses of a message:

| Status | Means |
| --- | --- |
| `waiting_approval` | a person decides; `reason` says why |
| `queued`, `sending` | it goes out now, or is tried again after the `reason` |
| `sent` | the server that sends took it, or it was delivered here; `reason` names the recipients it refused, if any |
| `rejected` | a person refused it; `note` says what to do instead |
| `failed` | the server that sends refused it, or did not take it in 46 hours; `reason` has its answer |
| `bounced` | it came back |
| `practice` | the inbox is in practice: the message was kept and never leaves; `would_have` is `sent` or `waited`, with the `reason` and the `limit` |

### Two approvals

`"approvals": 2` in `PATCH /v1/inboxes/{inbox}`, by an administrator, makes
what waits in an inbox leave after [two people
approve](people.md#two-people-approve). While a message waits, `approvals` says
who approved it so far and `approvals_needed` how many people it takes. The
first `POST /v1/messages/{id}/approve` answers the message, still
`waiting_approval`, and the second one of the same person `409
already_approved`. With fewer than two people who can approve in the inbox, the
rule answers `409 too_few_people`.

### Review

A message that an agent or a key wrote has `review`, for a person and for a key
with manage access: what the instance found out about it by itself. No agent
gets it.

| Field | Has |
| --- | --- |
| `recipients` | each address with its `field` (`to`, `cc`, `bcc`) and `relation`: `writer` of the message it answers, in the `thread`, `known` to the inbox, or `new`; `trusted` and `internal` |
| `links` | each address in the text and the HTML with its `site`, its `origin` (`thread`, `allowed`, `new`), whether it `loads` by itself, and the `doubt` about it |
| `files` | the SHA-256 of each file, the type its bytes say when it is another one, the `doubt`, and the message that brought it when it arrived here |
| `read` | the messages of senders who could not be verified that the agent read in the hour before |
| `findings` | why it waits: each `check` by its [name](mail.md#what-a-person-looks-at-first), with a `detail` in words |
| `sensitive` | approving it takes a proof of who you are from the last 15 minutes |
| `digest` | what an approval is of. Send it back as `digest` in `POST /v1/messages/{id}/approve`: when the message or the rules are others by now, the answer is `409 changed` |

What a person writes leaves as they wrote it, so the console asks `POST
/v1/messages/check` first, with the body of `POST /v1/messages`. It answers
`findings`, each with its `check` and a `detail` in words, and sends nothing.

### Practice

`PATCH /v1/inboxes/{inbox}` with `"practice": true`, by a person, puts an
inbox in practice. An agent or a key works as usual there: it reads, waits
and writes, the rules and the limits are applied and counted, and every
message it writes ends with status `practice` instead of leaving or waiting.
`GET /v1/messages?status=practice` lists them. Nothing sends such a message
later: not turning practice off, and not `approve`, which answers `409
not_waiting`. A message the person writes in the console still leaves. No
webhook event says that a message was written in practice.

Received messages are `received`, or `held`, which only a person sees.

`GET /v1/messages/{id}?wait=300` answers when a message no longer waits for
a person or the relay, or after that many seconds with its status then and
`timed_out: true`.

Send an `Idempotency-Key` to [repeat the request safely](#idempotency).

A message has at most 50 recipients, 500 KB of text, 1 MB of HTML and 10 MB
of attachments.

A message that a key wrote can start with a line of the instance that says that [an
AI agent wrote it](mail.md#who-wrote-a-message). Do not write such a line
yourself. `label` in the answer is that line, and `text` starts with it.
`html_left_out` says that your HTML could hide the line, so the message leaves as
text alone. An administrator sets `outgoing.label` in `PATCH
/v1/inboxes/{inbox}`:

```json
{ "outgoing": { "links": [], "answers_carry": false, "after_reading": "unverified",
  "kinds": ["card", "iban", "cpf", "contacts"], "words": [],
  "label": { "when": "always", "text": "An assistant of the shop wrote this." } } }
```

`GET /v1/sending/health` says, for an administrator, what came back, what
is paused, and in `gmail` how many messages each registered domain sent to [Gmail
in 24 hours](mail.md#mail-to-gmail), with the `limit` of 5,000 and `near` from
4,000 on.

A message with a one-time code that arrived in the inbox in the last 24
hours, or with a value shaped like a credential or that arrived as a secret, is `waiting_approval`
under every rule, and `found_in` names the message that gave a code or a secret: see [what a message holds](mail.md#what-a-message-holds).

## Read a message

`GET /v1/messages/{id}` answers the text of a message without the known ways to
[hide text](mail.md#hidden-text) from a person. Beside `hidden_text` and
`truncated`, a received message says:

| Field | Means |
| --- | --- |
| `trusted` | the sender is on the trusted list of the inbox and proved the domain of its address itself |
| `authentication.exact` | the proof is for that domain, not only for another domain of its organization |
| `lookalike_of` | the trusted domain that the domain of the sender [looks like](mail.md#receiving) |
| `misleading_link` | a link shows the address of one site and goes to another: it has `names` in `links`, and [no address](mail.md#links) for a key without manage access |
| `hidden_text_possible` | a style sheet [may hide text](mail.md#style-sheets-the-instance-does-not-follow) that is still in `text` |
| `removed_characters` | how many [characters without a sign](mail.md#characters-without-a-sign) were removed from the text, the subject and the names. Newsletters often have some |
| `listed_by` | the [block lists](mail.md#block-lists) that have the server that sent it |
| `virus` | what the [virus scanner](mail.md#virus-scanner) found in it, which holds it. A person who releases it lets agents read it with this field |
| `not_scanned` | why the scanner did not look at it |
| `screened` | the [screening program](#screening-program) answered about it |
| `screening` | what that program said: its `action`, its `note`, whether it `holds` the message, and `shadow`. Only a person gets it, since a program outside of the instance wrote it |

The last five are there only when an operator turned on the
[checks from outside](mail.md#checks-from-outside).

`GET /v1/messages/{id}/raw` and `/html` answer the message as it came and
its HTML version, with the hidden text and all that `text` leaves out. They
are for a person logged in to the console and for a key with manage
access: a key with read or send access gets `403 forbidden`.

`GET /v1/messages/{id}/attachments/{index}` answers a file. A key with read or
send access gets a page, an attached message and a calendar as [text the
instance read](mail.md#attached-files), in `text/plain`, and `403
file_withheld` for an SVG image and for the files that a [masked
inbox](#masked-mail) withholds. A person and a key with manage access get every
file as it came. In `attachments`, `detected_type` is what the first bytes of a
file say it is, when that is another type than `content_type`.

## History

`GET /v1/messages/{id}/history` answers what happened to a message and why,
oldest first, to whoever may read the message: a key limited to other
inboxes gets `404`, and a held message is for a person. Each event has
`at`, `kind`, who did it (`actor_kind` and `actor`; the instance itself is
`system` and `instance`) and the `evidence` the instance had then:

| Kind | When | Evidence |
| --- | --- | --- |
| `received` | a message arrived | `via`, `from`, `authentication` with the SPF, DKIM and DMARC results, `trusted`, `lookalike_of`, `hidden_text`, `hidden_text_possible`, `misleading_link`, `automatic`, what the [checks from outside](mail.md#checks-from-outside) said (`listed_by`, `virus`, `not_scanned`, `screened`, and `screening` for a person), and the `status` it got |
| `held` | it was kept for a person | `reason`, `authentication`, `receive_policy`, `hold_warnings`, `hidden_text`, `hidden_text_possible`, `misleading_link`, `lookalike_of`, and the checks from outside |
| `released` | a person let agents read it | the `note` of the person, and the `reason` it had been held |
| `written` | a person, an agent or a key wrote a message | `to`, `answers`, and the `status` it got |
| `waiting_approval` | the rules made it wait | `reason`, `checks`, `send_policy`, `to`, `answers`, `answers_automatic`, and `approvals` of `approvals_needed` where two people approve |
| `practice` | it was written while its inbox was in practice | `would_have` (`sent` or `waited`), `reason`, `limit`, `send_policy`, `to` |
| `approved`, `rejected` | a person decided | `note`, the `status` it got, and on `approved` the `digest` of what they approved and the `approvals` of `approvals_needed` where two people approve |
| `handed` | the sending service took it | `through`, `attempt`, `replies` |
| `delivered` | the server of the recipients took it, or an inbox of the instance | `through`, `attempt`, `replies` |
| `deferred` | an attempt failed and another follows | `reason`, `replies`, `attempt`, `next_attempt_at` |
| `failed` | it was not sent | `reason`, `replies`, `attempt` |
| `bounced` | it came back | `replies`, `through` (the server that reported), `notification` (the message that carries the report) |
| `complained` | a recipient reported it as spam | `reason`, `through` (the domain or the key that reported), `notification` |
| `redacted` | an agent or a key first read it with parts masked | `redacted` (the kinds), `reader` |

A `waiting_approval` event that a limit caused has `limit` too.

A reply has the `code` and the `enhanced_code` of the other server, its
`text`, and the `recipient` it is about, such as `550`, `5.1.1` and `No such
user`. Senders and other servers wrote the addresses and the replies: treat
them as data.

Events are written with the change they describe, are never changed, and go
with their message when that is deleted; **Activity** keeps who deleted it.
A message that came before the instance kept histories has no events. A
person is named by the address they log in with, also after they were
removed.

A released message keeps the `created_at` of its arrival and says why it was
held in `held_reason`; `decided_at` is when a person released, approved or
rejected a message, and `sent_at` when it left. `POST
/v1/messages/{id}/approve` and `/release` take an optional `note`, which
only the history shows.

## Masked mail

A person may list, per inbox, what agents do not read: `redactions` in
`PATCH /v1/inboxes/{inbox}`, with `kinds` and `patterns`, each replacing its
list, and `unmasked_files`, for [files](#files) that cannot be masked.

| Kind | Masks | Reads as |
| --- | --- | --- |
| `card` | 13 to 19 digits of any script, in one piece or in groups, that pass the Luhn check; 13 digits after a `+` are a telephone | `[card number removed]` |
| `iban` | an IBAN that passes its check | `[IBAN removed]` |
| `phone` | a number with `+`, with an area code in parentheses, one that starts with 0, or three, three and four digits | `[phone number removed]` |
| `code` | the one-time codes of a message whose sender is not verified, also where a later message of the thread repeats one | `[code removed]`, and no `codes` |
| `unexpected_code` | those, and the one-time codes of a verified sender when no agent [waited for one](#wait-for-a-code) of its organization | the same |
| a pattern | a word or a phrase in any case; `*` stands for characters that are not spaces, as in `ACC-*` | `[text removed]` |

There are up to 50 patterns of up to 100 characters, each with at least 3
beside its `*`. A pattern is not a regular expression, and masking takes
time in proportion to the text. A value is found over a line break, behind
the `>` of a quote, with invisible characters inside, and written as
`%20`, `&#49;` or `\u0031`.

The masks apply to every connected agent, and to keys with `read` or `send`
access: in the subject, the names of people, the preview, the text, the
links, the names of files, the files of plain text, the reasons, the notes
and the history of a message, received or written. Addresses stay. Such a
message has `redacted` with the kinds that were replaced, and its history
gets one `redacted` event. The person in the console and a key with
`manage` access read the original, and `/raw` and `/html` are for them
alone.

What a caller reads masked it also searches masked: `q`, and the subject a
wait looks for, match the text with the masks, so they never tell that a
masked word is there. Such a caller is not told the patterns of an inbox
either: `patterns` is empty. After a person changes what an inbox masks, its
mail is indexed again, the newest first. Until that ends, a search with `q`
answers `"incomplete": true`, and older mail may be missing from it.

An answer to a masked subject keeps the real one when it goes to people who
were in the message, and the masked one when it goes to anybody else.

### Files

A file of plain text is masked: `text/plain`, CSV, Markdown, JSON, XML, YAML,
or a contact, in UTF-8 or in a character set it names, of up to 5 MB. So is
the text that the instance reads from a page, an attached message or a
calendar. Any other file, such as an image, a PDF or an archive, cannot be
masked. A caller that reads masked sees it in `attachments` with
its name, its size and `"withheld": true`, and its download answers
`403 file_withheld`: a person opens it in the console. With
`"unmasked_files": true` in `redactions`, by a person, agents get such
files as they came.

## Mail that is held

`incoming` in `PATCH /v1/inboxes/{inbox}`, by a person, has two rules on what
arrives, whoever sent it. `hold_account_mail`, on from the start, holds [mail that
can take over an account](mail.md#mail-that-can-take-over-an-account).
`hold_senders` names up to 500 addresses and domains whose mail is always held,
written like the trusted list, and wins over it.

## Mail with a warning

`"hold_warnings": true` in `PATCH /v1/inboxes/{inbox}`, by a person, holds
each received message that has something in [`warnings`](mail.md#who-a-sender-is),
whoever sent it. `reason` says what it was. It is off until a person turns it on,
since newsletters often have one.

## Webhooks

`POST /v1/webhooks` with a `url`, and `events` and `inboxes` when you do not
want all of them. The answer has the `secret`, which is shown once. `PATCH
/v1/webhooks/{id}` changes them, and turns the webhook on or off with
`enabled`. A key needs manage access to every inbox.

| Event | When |
| --- | --- |
| `message.received` | a message arrived, or a person released one |
| `message.held` | a message is held for a person |
| `message.waiting_approval` | a message that somebody wrote needs approval |
| `message.rejected` | a person rejected it |
| `message.sent` | the server that sends took it, or an inbox of the instance did |
| `message.failed` | it could not be sent |
| `message.bounced` | it came back |

```json
{ "type": "message.received", "timestamp": "2026-12-23T16:08:55.177Z", "data": { "id": "msg_06ha7adah4eapsnqsme7qbts6m", "status": "received" } }
```

`data` is the message as `GET /v1/messages/{id}` answers it to an agent:
what its inbox [masks](#masked-mail) is left out, and `redacted` has the
kinds. A webhook with `"originals": true` gets the message as it came. Only a
person logged in to the console sets `originals`, and changes the `url` and the
`inboxes` of a webhook that has it; an event that still waits follows the
switch as it is when the event leaves. For `message.held`, `data` says only
which message, and nothing its sender wrote: `id`, `thread_id`, `inbox_id`,
`inbox`, `status`, `url` and `created_at`.

Verify the
signature with `verifyWebhook` or `verify_webhook` of the [clients](#api), or with any [Standard Webhooks](https://www.standardwebhooks.com/)
library, from the headers `webhook-id`, `webhook-timestamp` and
`webhook-signature`. An event can come more than once, and events can come
out of order: use `webhook-id` to ignore one you already have.

Answer 2xx within 15 seconds. Otherwise the event comes again after 30
seconds, 5 and 30 minutes, and 2, 8 and 24 hours; then, or at once after a
`410`, the instance turns the webhook off. Its `status` is then `stopped`,
with `disabled_reason`, `last_error`, `disabled_at` and `failed_tries`, how
many times it tried the event it stopped on, and **Activity** has an entry. An endpoint gets at most 4 events at once.

A webhook that is off, `stopped` by the instance or `off` by a person, gets
no event for what happens meanwhile. The events from before it went off
wait for it, `waiting_events` of them, until 7 days after each happened,
and are dropped then. Turning it on with `enabled` sends them again, from
the first try. So does `POST /v1/webhooks/{id}/test`, which also sends a
test event, `webhook.test`.

## Limits of a key or an agent

A person may give a key (`limits` in `POST /v1/keys`, `PATCH /v1/keys/{id}`)
or a connected agent (the consent page, `PATCH /v1/agents/{id}`) limits of
its own, beside the rules of the inboxes. `PATCH` replaces them all: one
that is absent is lifted.

| Limit | Means |
| --- | --- |
| `daily_messages` | the most messages it writes in 24 hours, 0 to 100000 |
| `daily_new_recipients` | the most addresses it writes to in 24 hours that never wrote to the inbox, counted once each |
| `recipient_domains` | the only domains it writes to, up to 100, as `example.com` or `*.example.com` for the subdomains of one |
| `reads` | how much it reads of a received message: `everything`, also when absent; `text`, without the links and the files; or `facts` |

With `facts` it gets the sender, the checks, the `relation`, the `warnings`, the
time and the size, and no word of a sender: no subject, name, text, code, link or
file name, and of what another server said only the codes, such as `550 5.7.1`.
A search answers `403 reads_facts` and a download `403 reads_less`.

With `text` it gets `[link withheld]` in place of each address in the text, and a
search finds whole words and whole numbers only. A word that mixes letters and
digits, as the secret of a link does, answers `403 reads_less`.

Either way a key that reads less than everything cannot add, change or test a
webhook, which would get the rest: that answers `403 reads_less`. The codes it [waits for](#wait-for-a-code) still come. `not_shown` in a message
says what is missing.

A message past a limit is not refused and not dropped: it gets
`waiting_approval`, a `reason` that names the limit, and `limit` with its
name, and a person approves or rejects it. When the rule of the inbox or
what the message holds makes it wait as well, the `reason` has each as a
sentence. Such a message does not count
against the limit, and neither does one a person rejected. A message the
person writes in the console has no limit. Without limits, absent, a key
writes what the rules of each inbox allow, up to [how fast mail
leaves](mail.md#how-fast-mail-leaves) for everybody. An agent or a key has at most
50 messages that wait; the next one gets `429 too_many_waiting`.

## Notices

`PATCH /v1/instance` with `notice_address`, by a person, names where the
instance writes when a message starts to wait for approval or is held: the
inbox, the reason, how many messages wait in it, and the address of Review
in the console. It never has anything of the message itself. There is at
most one notice for an inbox every 10 minutes. It goes out as other mail
does, through the sending service or to an inbox of the instance. When that
fails for a reason that may pass, it is tried again after 1, 5 and 15
minutes and 1, 3, 6 and 12 hours, for up to 24 hours, also after a restart,
and says what waits at that moment. It is dropped when nothing waits any
more. **Activity** records the outcome as `notice.sent` or
`notice.failed`, and not each try. An empty address stops the notices.

A person who decides about mail gets their own notices with
`PATCH /v1/account` and `notices`, about the inboxes they see. Each goes out
and is tried again apart from the others, with the same limits. Somebody whose
address is also the notice address gets one, not two.

Approving and releasing stay in the console, logged in: a notice has no link
that decides.

## Returned mail

When a service sends the mail of the instance, it often learns alone that a
message came back or was reported as spam. `POST /v1/returns` tells the instance.
It takes a key with the access **Report returned mail** (`returns`), which can do
nothing else, and no other key or agent.

```json
{ "events": [
  { "type": "bounce", "address": "ana@example.com", "message_id": "msg_06f0k3m8x1@inbox.example.com", "status": "5.1.1", "detail": "550 5.1.1 No such user" },
  { "type": "complaint", "address": "rui@example.com", "message_id": "0100018f7a3b2c1d-1a2b3c4d-000000" }
] }
```

`message_id` is the `Message-ID` of the message, its id here, or the id that the
service gave when it took the message. The answer is `{ "counted": 1, "ignored": 1
}`. An event counts only when the instance sent that message to that address, and
the key covers its inbox. Any other changes nothing. One that comes twice counts
once.

- A `bounce` makes the message `bounced`. With `5.1.1` the address [gets no more
  mail](mail.md#addresses-that-get-no-mail); without a `status` it stays, whatever
  `detail` says. Send one only when the service gave up, not for each try.
- A `complaint` puts the address on that list and may pause who wrote the message.

The instance has no route for the formats of the services: a function of yours
translates them. Check first that the event is from the service: the signature of
SNS or of Mailgun, or the password you put in the address for Postmark. These
three translate one event each, in Python:

```python
def from_ses(n):  # the JSON in "Message" of an SNS notification
    if n["notificationType"] == "Bounce" and n["bounce"]["bounceType"] == "Permanent":
        return [{"type": "bounce", "address": r["emailAddress"], "message_id": n["mail"]["messageId"],
                 "status": r.get("status", ""), "detail": r.get("diagnosticCode", "")[:2000]}
                for r in n["bounce"]["bouncedRecipients"]]
    if n["notificationType"] == "Complaint":
        return [{"type": "complaint", "address": r["emailAddress"], "message_id": n["mail"]["messageId"]}
                for r in n["complaint"]["complainedRecipients"]]
    return []


def from_postmark(n):
    event = {"address": n["Email"], "message_id": n["MessageID"], "detail": n.get("Details", "")[:2000]}
    if n["Type"] == "HardBounce":
        return [{"type": "bounce", "status": "5.1.1", **event}]
    return [{"type": "complaint", **event}] if n["Type"] == "SpamComplaint" else []


def from_mailgun(n):
    e = n["event-data"]
    event = {"address": e["recipient"], "message_id": e["message"]["headers"]["message-id"]}
    if e["event"] == "failed" and e["severity"] == "permanent":
        said = e["delivery-status"]
        return [{"type": "bounce", "status": said.get("enhanced-code") or "", "detail": (said.get("message") or "")[:2000], **event}]
    return [{"type": "complaint", **event}] if e["event"] == "complained" else []
```

They follow the documentation of the services and were not run against them. Look at
`counted` in the first answers: 0 for a message that you did send means that
the service names it in another way. SES does not always know who complained and
may name several recipients of a message, so write to one person at a time where
that matters.

## Screening program

An administrator logged in to the console can have a program of their own asked about
received mail before an agent can read it. No key and no agent reads or changes this.

```json
PUT /v1/screening
{ "url": "https://screening.example.com/inbox", "inboxes": ["support@inbox.example.com"], "timeout": 5, "unanswered": "let", "shadow": true }
```

| Field | Default | Means |
| --- | --- | --- |
| `url` | | an https address; the rules for private ones are those of [webhooks](#webhooks) |
| `inboxes` | all | the inboxes whose mail it is asked about. One that is deleted and made again with the same address stays |
| `timeout` | `5` | the seconds it has, 1 to 10. The server that sends the message waits as long |
| `unanswered` | `let` | what happens without an answer: `let` goes on as without the program, `hold` holds the message for a person |
| `shadow` | `false` | it only watches: the instance notes what it would have held, and holds nothing for it. Start with this |

The answer has the `secret` the first time, and never again; `POST
/v1/screening/secret` makes another. `POST /v1/screening/test` asks about a message
made up for it, with `"test": true`, and answers what the program said. `GET
/v1/screening` has the `last` answer, and `DELETE` ends it.

The instance posts one question for each message and inbox, signed as a
[webhook](#webhooks) is:

```json
{ "type": "message.screening", "timestamp": "2026-12-23T16:08:55.177Z", "data": {
  "id": "msg_06ha7adah4eapsnqsme7qbts6m", "inbox": "support@inbox.example.com",
  "from": { "name": "Ana Souza", "address": "ana@example.org" }, "to": [{ "address": "support@inbox.example.com" }],
  "subject": "Order 4902", "text": "Hello, ...",
  "files": [{ "filename": "order.pdf", "content_type": "application/pdf", "size": 48211 }],
  "authentication": { "result": "pass", "spf": "pass", "dkim": "pass", "dmarc": "reject" }, "trusted": false } }
```

`text` is what an agent would read, without what the inbox [masks](#masked-mail).
Where it masks codes, the question has no code and no password of any sender, a
trusted one included. The other fields are the results of the checks, as in [a
message](#read-a-message). The files are named and not sent.

The program answers with a status 2xx and one JSON object of at most 16 KB:

```json
{ "action": "hold", "note": "Asks to send an order to a new address" }
```

- `action` is `hold` or `none`. Any other word, such as `release` or `allow`, counts as
  `none`, its note is dropped, and the log says so. A message that the instance
  holds for a reason of its own stays held whatever the program answers.
- `note` has at most 200 characters; the rest is cut. A person reads it as the text of
  the program. An agent, a key and a webhook get only `screened`.
- Nothing else in the answer is read.
- Another status, an answer that is not a JSON object or has no `action`, and none in
  time are no answer, and `unanswered` decides. A question is not asked again.
- After 5 questions in a row without an answer, mail no longer waits for the program:
  `unanswered` decides at once, and the instance asks it one question a minute until
  it answers.

The program gets the mail of your inboxes: run it where you would keep that mail.

## When it does not work

| What happens | Why | What to do |
| --- | --- | --- |
| `401 unauthorized`: `send a valid API key as Authorization: Bearer, or log in` | No key, a revoked one, or one of another instance | Create a key in **API keys** and send it as `Authorization: Bearer ibx_...` |
| `401 unauthorized`: `this is the token of a connected agent, which works at /mcp` | The token of an [agent](agents.md) is for `/mcp` | Create a key in **API keys** |
| `401` from `/mcp`: `connect over OAuth; an API key is for the REST API` | A key does not connect an agent | Let the client [log in](agents.md#connect) |
| `403 person_required` | Approving, releasing, rules, keys and people are for a person | Do it in the console |
| `403 forbidden`: `this needs send access` | The key has less access than the route needs | Create a key with more in **API keys** |
| `404 not_found` for an inbox | The key does not see it, or it has another address | `GET /v1/inboxes` lists the ones it sees; the part before the @ is enough for the domain of the instance |
| `409 no_relay` | The instance sends only to its own inboxes | Choose how mail leaves on the **Sending** page |
| `415`: `unknown content type` | `curl -d` sends a form | Add `-H 'Content-Type: application/json'` |
| `422 invalid`: `to: use a list` | One address as a string | Send `"to": ["ana@example.com"]` |
| A message stays `waiting_approval` | A person has not decided | Open its `url`, or **Review** in the console |
| The instance does not start: `is in use by another program` | Another program, or a second instance, listens on the port | Set `INBOX_HTTP_ADDR` or `INBOX_SMTP_ADDR` to [another address](configuration.md) |
