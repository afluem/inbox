# Sample mail

`inbox demo` runs an instance with the use cases of this folder, each with its
inboxes and some days of mail. `inbox demo shop` has only one, and from a clone
`just demo` builds it first. Nothing leaves your machine, and Ctrl-C removes it
all.

| Use case | Shows |
| --- | --- |
| [assistant](assistant/case.toml) | An agent arranges the days of a person: time zones, copies, invitations, and a line in every message, sent or waiting, that says that an AI assistant wrote it |
| [finance](finance/case.toml) | Invoices checked against orders, a forged change of bank details, instructions hidden for agents, payment advice that leaves after two people approve it, a second administrator, an open invitation and a file in which the virus scanner finds something |
| [hiring](hiring/case.toml) | Candidates, interviews, a second domain with DNS records missing, a person who approves and one who only reads |
| [hotel](hotel/case.toml) | Seven languages, text from right to left, long names, no subject, also on a message that waits for approval, many files |
| [operations](operations/case.toml) | A long list of alerts, an incident, reports of security problems |
| [pilot](pilot/case.toml) | An agent on trial: an inbox in practice, limits per agent and per key, an agent that reads only facts, card numbers and codes masked for the agent, a form it cannot open, a webhook that gets originals, mail held for a link that names another site |
| [partners](partners/case.toml) | Mail that goes out first: refused, returned and queued messages, a recipient who called one spam, addresses that get no more mail, a key that may not send alone since three came back, a webhook that is down |
| [shop](shop/case.toml) | Customers whose every answer waits for a person, mail with words that only an agent would read, also in invisible characters and in a file that is not what its name says, and an answer that a stranger dictated: new people, a hidden copy, a picture that reports back and a file that was for the shop. A block list has the server of one customer, and the screening program holds another mail |
| [signups](signups/case.toml) | One-time codes and links, a forged code, a link that names another site, a sender whose domain looks like a trusted one, a stranger who writes as a service, links that take over an account and are held, answers that wait for the code or the password in them, tests of a sign-up |

## Add a use case

A use case is a folder with `case.toml` and the files its messages carry.
`go test ./samples` plays every use case and
says what is wrong with it.

Every `ago` is a time before the start, such as `2d3h` or `45m`, so the mail is
always recent. A date, a weekday or an hour inside a text soon contradicts it:
write "tomorrow" or leave it out. Every address outside the instance ends in `.example`, `.test`,
`example.com`, `example.net` or `example.org`, and every person is invented.

| Table | Keys |
| --- | --- |
| top | `title` |
| `[[domain]]` | `name`; `records`: `all`, `some` or `none` of its DNS records exist. Needed for an inbox outside `inbox.example.com` |
| `[[inbox]]` | `address`, without the domain for one at `inbox.example.com`; `name`; `receive_policy`: `anyone` or `trusted`; `send_policy`: `approval`, `replies` or `anyone`; `approvals = 2`: what waits leaves after two people approve it; `trusted`, addresses, domains and `*.domain` for subdomains; `daily_limit`; `practice = true`: what agents and keys write there never leaves; `mask`: any of `card`, `iban`, `phone`, `code` and `unexpected_code`, and `mask_words`, masked in what agents read; `unmasked_files = true`: agents still get the files that cannot be masked; `hold_warnings = true`: mail with a warning is held; `hold_senders`, addresses and domains whose mail is always held; `links`, sites that links may go to; `answers_carry = true`: what goes out alone may have new links, files and invitations; `wait_words`, words that make a message wait; `label`: `off`, `unattended` (the default), `first` or `always`, when a message says that an AI agent wrote it, and `label_text`, in what words |
| `[[person]]` | Somebody who logs in besides the administrator, with the same password: `email`; `role`: `reader`, `approver` or `admin`; `inboxes`, all without it; `invited = "2d"`: they were invited 2 days ago and did not join yet |
| `[[agent]]` | An agent connected over MCP: `name`; `access`: `read`, `send` or `manage`; `inboxes`, all without it; its limits `daily_messages`, `daily_new_recipients`, `recipient_domains` and `reads`: `text` or `facts`, none without them |
| `[[key]]` | An API key: the same, and `access` may be `ingest` or `returns` |
| `[[webhook]]` | `path`, on this machine, where one that starts with `down` answers 503; `events`; `inboxes`; `originals = true`: it gets what the inboxes mask |
| `[screening]` | A program that is asked about the mail of `inboxes`. An instance has one, so one use case can have it |
| `[[mail]]` | A message that arrives: `id`, `ago`, `to`, `from`, `cc`, `subject`, `text`, `html` and `attachments` |
| | `answers`: the `id` of an earlier message; the subject may then be left out |
| | `sender`: `verified` (the default), `unverified`, or `forged`, which is held |
| | `automatic = true`: a program wrote it |
| | `status`: `received` (the default) or `held`; `released = "5m"`: it was held, and a person released it 5 minutes later; `released_by`: the email of a person, without it the administrator |
| | `read_by`: the name of an agent or a key that reads it, which its history shows when the inbox masks a part of it |
| | `listed = true`: a block list has the server that sends it; `virus`: what the virus scanner finds in it, which holds it; `screened`: what the screening program writes when it holds it, in an inbox of `[screening]` |
| `[[send]]` | A message that goes out: `id`, `ago`, `inbox`, `to`, `cc`, `bcc`, `subject`, `text`, `html`, `attachments` and `answers`, which stands for `to` and `subject` |
| | `by`: the name of an agent or a key, or the email of a person; without it, the administrator |
| | `status`: `sent` (the default), `waiting_approval`, `rejected`, `failed`, `bounced`, `queued`, or `practice` in an inbox in practice |
| | `decided = "4m"`: a person approved or rejected it 4 minutes later; `decided_by`: the email of a person, without it the administrator; `note`: why it was rejected |
| | `approved = "4m"`: in an inbox with `approvals = 2`, a person gave the first approval 4 minutes later; `approved_by`: the email of a person, without it the administrator. Who writes a message approves it with that |
| | `error`: what the other server said, `550 5.1.1 No such user` for one that failed or bounced and `451 4.3.0 Try again later` for one that is queued |
| | `complained = "25m"`: its recipient called it spam 25 minutes later, which the key with access `returns` reports |

An address that refuses a message, or makes it wait, does so in every use case:
give it to no other message.

`html` names a file; `attachments` is a list of files. The rules of the instance
decide what waits and what is held, as they do for real mail, and the test
compares that with `status`.
