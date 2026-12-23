# Mail

## Addresses

An instance starts with one domain, its hostname. Mail to
`name+anything@domain` arrives in the inbox `name@domain`, so one inbox can
serve several sign-ups; filter with `to=+anything`.

To use another domain, a person adds it in **Domains**, which lists the DNS
records and checks them. Use a domain or a subdomain that has no other mail,
since its MX record will point here.

## Receiving

Each message is checked with SPF, DKIM and DMARC before an agent can read
it:

| The sender's domain | Result | The agent |
| --- | --- | --- |
| proves it sent the message | `pass` | reads it |
| says nothing about forged mail | `none` or `fail` | reads it, marked as not verified |
| asks receivers to refuse forged mail, and this is one | `fail` | does not see it; a person does |
| cannot be asked, or has a DMARC record that makes no sense | `none` | does not see it; a person does |

A held message is in **Review**, where a person releases or deletes it. An
API key or an agent gets `403 held` for it, and it is in no list: an agent
sees only how many there are. When a
person releases it, it arrives for the agent at that moment.

An inbox receives from anyone, or only from the **Trusted** list of its
rules: addresses and domains, one per line. In that case mail from others
is held too, except from a verified person the inbox already wrote to in
the same thread.

What the agent reads is the text. HTML becomes text, with what an inline
style or the `hidden` attribute hides left out and `hidden_text` set. Text
hidden through a class in a style sheet is not detected. One-time codes and
links are in fields of their own. The text has at most 200 KB and the list
at most 50 links; `truncated` says when something was cut.

## Sending

Each inbox has one rule, which only a person changes:

| Rule | `send_policy` | Goes out alone |
| --- | --- | --- |
| After approval (default) | `approval` | nothing |
| Answers and trusted recipients | `replies` | mail whose every recipient is trusted, or is the verified sender of the message it answers |
| To anyone | `anyone` | everything |

The rest waits in **Review** with status `waiting_approval`. A person
approves it, or rejects it with a note that the agent reads. Whatever the
rule:

- an answer to a message a program sent waits for a person, which stops two
  agents on different servers from writing to each other forever. Between
  inboxes of the same instance answers go out, and the daily limit ends such
  a loop;
- an inbox sends at most its daily limit, 100 messages in 24 hours unless a
  person changes it. Messages deleted since count, and rejected ones do not;
- every message says `Auto-Submitted: auto-generated` (RFC 3834), so
  vacation replies stay quiet.

A person who writes from the console sends at once.

Mail between inboxes of the same instance is delivered inside it and needs
no relay.

## Send through a relay

The instance sends to other servers through an SMTP server you already have
or any sending service:

```
INBOX_RELAY_URL=smtp://user:password@smtp.example.net:587
```

`smtp://` requires STARTTLS and `smtps://` is TLS from the start, port 465.
Percent-encode special characters of the password. For a password in a file,
use `INBOX_RELAY_URL_FILE`.

At the service, verify the domain you send from and add the SPF and DKIM
records it gives you. **Domains** shows whether SPF and DMARC exist.

A message the relay refuses for now is tried again after 1, 5 and 15 minutes
and 1, 3, 6, 12 and 24 hours. One it refuses for good, or still refuses
after the last try, is `failed`, with its answer in `reason`. A bounce that
comes back to the inbox makes it `bounced`; one that the domain of its
sender disowns does not count.

The instance records that a message was sent as soon as the relay takes it.
If the process is killed in between, the message goes out again after the
start: a recipient may then get two copies with the same `Message-ID`.
