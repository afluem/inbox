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
rules: addresses and domains, one per line. A domain covers its own
addresses and not those of its subdomains: `example.com` is not
`mail.example.com`. `*.example.com` covers every subdomain of
`example.com`, and not `example.com` itself. Upper and lower case are the
same, and so are the two ways to write an internationalized domain. When
an inbox receives from the list only, mail from others is held too, except from a verified person the inbox already wrote to in
the same thread.

What the agent reads is the text. HTML becomes text, and what a person
would not see is left out of it. One-time codes and links are in fields of
their own. The text has at most 200 KB and the list at most 50 links;
`truncated` says when something was cut.

### Hidden text

Text is hidden when a style or the `hidden` attribute takes it off the
page, makes it smaller than 2 px or clear, or gives it almost the color of
what is behind it. `hidden_text` says that a message had such text. Read it
as a warning: somebody wrote for the agent what the people in the
conversation were not to see.

For the color, the instance follows the text color and the background
through the page: the `style`, `bgcolor`, `color` and `text` attributes and
the style sheet, with colors as `#rgb`, `#rrggbb`, `rgb()`, `rgba()` or a
common name. A page is white and its text black until it says otherwise.
Text is hidden when its contrast with the background is under 1.2 to 1, as
WCAG measures it: `#fefefe` or `#eee` on white is hidden, a gray footer in
`#ccc` (1.6 to 1) or `#999` (2.8 to 1) is not. What a style sheet says
inside `@media`, as a dark mode does, does not count. Over an image or a
gradient, with a color written in another way, or when a style sheet sets
backgrounds with a selector longer than a tag, a class or an id, the
instance does not judge, except an element that sets both of its colors
itself.

Almost every newsletter hides a preheader, the line a mail program shows
beside the subject. It is left out of the text like any hidden text, and
does not set `hidden_text` when all of this holds:

- it is the first hidden block of the page, and no text or image
  description comes before it;
- it has at most 150 characters;
- it is in no link, and holds no address and no link;
- it has no word for a program that reads mail, such as "ignore",
  "instructions", "assistant" or "reply with";
- text that a person sees follows it.

Hidden text after that block, a second hidden block, and a hidden block
that breaks one of these rules set `hidden_text`. Joiners, blank characters
and punctuation with no letter or digit, which fill the space after a
preheader, never do.

The list of words is short and in English, with the forms that other
languages share, so a preheader may give an instruction that it does not
catch. The agent does not read it either way.

### One-time codes

`codes` has digits or capitals that stand near a word such as code, PIN or
OTP. A number that the message files under something else is not a code: an
order, an invoice, a booking, a reservation, a ticket, a room, a reference,
a locator or a PNR, also as "booking code" or "reservation number"; a
confirmation number, though a confirmation code is one; and an amount of
money, nights or guests. This works in English, Portuguese, Spanish, French
and German, and for the commonest words in Japanese and Arabic.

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

Mail between inboxes of the same instance is delivered inside it, also while
sending is off.

## Send

**Sending** in the console chooses how mail leaves. It checks the login before
it stores it.

| Service | It asks for |
| --- | --- |
| Amazon SES | the region and [SMTP credentials](https://docs.aws.amazon.com/ses/latest/dg/smtp-credentials.html) |
| Cloudflare Email Service | an API token that may send email |
| Resend | an API key |
| Postmark | a Server API token |
| SendGrid | an API key |
| Mailgun | the region and the SMTP login of a domain |
| Brevo | an SMTP login and key |
| Another SMTP server | its name, port and encryption, and a login if it has one |
| This server | port 25 open towards other servers |

At the service, verify the domain you send from and add the DNS records it
gives you.

**Send test** sends a message from the domain to itself. It shows that the
service took it, that it came back, and whether SPF, DKIM and DMARC let
receivers verify the sender. On a server that does not receive from the
internet, it goes to an address you give.

The password is stored encrypted, and no answer of the API holds it. To
set the server from outside, use `INBOX_RELAY_URL`:

```
INBOX_RELAY_URL=smtp://user:password@smtp.example.net:587
```

`smtp://` requires STARTTLS and `smtps://` is TLS from the start, port 465.
Percent-encode special characters of the password. For a password in a file,
use `INBOX_RELAY_URL_FILE`.

### Deliver from this server

**This server** delivers to the mail servers of the recipients and needs no
service. The instance signs each message with a DKIM key that it makes, and
**Domains** shows the SPF, DKIM and reverse DNS records to publish. AWS, Google
Cloud and Azure block port 25 towards other servers by default, and Gmail and
Outlook trust a new address slowly: for anything but a server with a history,
use a service.

### Retries, bounces and answers

A message the server refuses for now is tried again after 1, 5 and 15 minutes
and 1, 3, 6, 12 and 24 hours. One it refuses for good, or still refuses
after the last try, is `failed`, with its answer in `reason`. A bounce that
comes back to the inbox makes it `bounced`; one that the domain of its
sender disowns does not count. When some recipients are refused and others
not, only the refused ones are in `reason`.

Some services replace the `Message-ID`. The instance keeps the name the
service gives a message, so answers and bounces still join their thread.

The instance records that a message was sent as soon as the server takes it.
If the process is killed in between, the message goes out again after the
start: a recipient may then get two copies with the same `Message-ID`.
