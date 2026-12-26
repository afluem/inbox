# Mail

## Addresses

An instance starts with one domain, its hostname. Mail to
`name+anything@domain` arrives in the inbox `name@domain`, so one inbox can
serve several sign-ups; filter with `to=+anything`.

To use another domain, a person adds it in **Domains**, which lists the DNS
records and [checks them](#the-records-of-a-domain). Use a domain or a
subdomain that has no other mail, since its MX record will point here.

## Receiving

The server takes a message over SMTP only when every line of it ends in CR LF.
One with a CR or an LF alone gets `554`: servers disagree on whether such a
line can end the message, and the disagreement can hide a second message
inside the first. It also has [limits](operations.md#limits) for each network
that sends and each inbox, and answers `452` past them, which asks the other
server to try again later.

Each message is checked with SPF, DKIM and DMARC before an agent can read
it:

| The sender's domain | Result | The agent |
| --- | --- | --- |
| proves it sent the message | `pass` | reads it |
| says nothing about forged mail | `none` or `fail` | reads it, marked as not verified |
| asks receivers to refuse forged mail, and this is one | `fail` | does not see it; a person does |
| cannot be asked, or has a DMARC record that makes no sense | `none` | does not see it; a person does |

The instance does these checks itself. What a message says of its own, such as
in `Authentication-Results` or `X-Spam-Status`, counts for nothing.

A person can also have the inbox hold [certain senders](#who-a-sender-is), and it
holds [mail that can take over an account](#mail-that-can-take-over-an-account)
unless a person turns that off.

A held message is in **Review**, where a person releases or deletes it. An
API key or an agent gets `403 held` for it, and it is in no list: an agent
sees only how many there are. When a
person releases it, it arrives for the agent at that moment. An inbox can
also hold every message with a [warning](api.md#mail-with-a-warning).

An operator can [connect more checks](#checks-from-outside): block lists, a
virus scanner and a program of their own. All are off by default.

An inbox receives from anyone, or only from the **Trusted addresses and domains** of its
rules, one per line. A domain covers its own
addresses and not those of its subdomains: `example.com` is not
`mail.example.com`. `*.example.com` covers every subdomain of
`example.com`, and not `example.com` itself. Upper and lower case are the
same, and so are the two ways to write an internationalized domain. When
an inbox receives from the list only, mail from others is held too, except from a verified person the inbox already wrote to in
the same thread.

A sender is trusted when it is on the list and proves the domain of its
address itself. DMARC also takes the proof of another domain of the same
organization, such as a subdomain, unless the domain asks for strict
alignment: that makes a sender verified (`authentication.result` is
`pass`) and not trusted, and `authentication.exact` says which of the two
it was. An inbox that receives from the list only holds such mail from an
address of the list.

The instance reads DMARC as RFC 9989 has it. It looks for the record of a
domain, and then at the names above it, in 8 lookups at most. The records it
finds say what the organization of a domain is; no list of public suffixes
does. The `sp` of an organization is for its subdomains and `np` for names
that do not exist. `t=y` makes the policy one step milder: `reject` counts as
`quarantine`, and `quarantine` as `none`. `pct` has no effect. Several
records at one name count as none, and mail of a domain that has nothing else
is held. A domain without any record is proven only by itself: a signature
of a subdomain, or of the domain above it, does not make it `pass`.

A sender that is not on the list, from a domain that could be taken for
one that is, has `lookalike_of` with the trusted domain. A domain looks
like a trusted one when it is

- the same name once letters that look alike are one letter: `0` and `o`,
  `1` and `l`, `rn` and `m`, a letter with an accent, a Cyrillic or Greek
  letter in place of the Latin one, also written as `xn--`;
- one letter more, less or other than a trusted name of 5 letters or more,
  or the same letters with two neighbors in each other's place;
- the same name under another ending, such as `.net` for `.com`.

The message reaches the agent with `sender_trusted: false` and a notice
that names both domains, the console warns the person, and an answer to it
waits for a person under every rule but **To anyone**. The same goes for a
sender the inbox does not know whose domain could be taken for one of the
instance or for one the inbox writes to; there, another ending alone is no sign. A subdomain of a
trusted domain is no lookalike, and neither is a name that only contains
a trusted one, such as `partner-invoices.example` for `partner.example`.

### Who a sender is

`relation` says what the sender of a message is to the inbox. The instance finds
it out from its own records and the sender checks, not from the message:

| `relation` | The sender |
| --- | --- |
| `notice` | is a mail system, about a message this inbox sent |
| `trusted` | is on the trusted list, and proved it |
| `answer` | is verified, and answers a message this inbox sent to it |
| `written_to` | is verified, and got mail of this inbox before |
| `known` | is verified, and wrote before |
| `first` | is verified, and never wrote before |
| `unverified` | is whoever wrote that address there |

`warnings` has what speaks against believing a message, each with its `check`
and a sentence in `detail`:

| `check` | Means |
| --- | --- |
| `misleading_link`, `lookalike`, `hidden_text`, `hidden_text_possible` | what the fields `misleading_link`, `lookalike_of`, `hidden_text` and `hidden_text_possible` say |
| `false_notice` | it reads like a notice of a mail system, and is about no message this inbox sent, or nothing shows that a mail server wrote it |
| `false_thread` | it quotes a message of this inbox that is not here, or its subject says that it is an answer and it names none |
| `name_with_address` | the name of its sender shows another address than its own |
| `name_of_another` | its sender has the name of somebody else whom the inbox trusts or wrote to |
| `answers_elsewhere` | a sender the inbox knows asks for answers at another organization |
| `block_list`, `virus` | what the [checks from outside](#checks-from-outside) found, where an operator turned them on |

Under **Answers and trusted recipients**, an answer to a sender who imitates
another domain, name or notice, or who wants answers elsewhere, waits for a
person. A person can hold every message with a [warning](api.md#mail-with-a-warning),
and list senders in **Hold mail from** whose mail always waits, also trusted
ones, such as a bank.

A report about a message this inbox sent is a `notice` when it came to the address
that the instance gives with the message to the servers it delivers to, or when
it is verified and comes from `mailer-daemon@`, `postmaster@` or the like at the
relay or at the domain of a recipient. Through a relay, a report from another
server marks the message as `bounced` all the same, and has the warning.

Two people can have the same name, and somebody who writes from a new address
has one, so a warning is a reason to look and not a verdict.

### Mail that can take over an account

Whoever can write to a service in the name of the inbox can ask it to reset a
password, and the real link then arrives from the real sender. So the instance
holds a message, whoever sent it, when a link or a code in it lets who opens it

- reset a password, or use a recovery code;
- change the address of an account, or give the account or a domain away;
- turn off a second factor, or approve a device or a sign-in;
- approve a payout.

It looks at links with a secret in them and at codes. A message is held when

- the path of such a link says so, as in `/password/reset/9f8a7b6c5d4e3f2a`;
- its subject says so, and it has a code, such a link to the site of the sender,
  or a link whose text says so too;
- the text of its first link says so, and that link has a secret;
- the line of a code, or the line above it, says so.

It knows the words in English, Portuguese, Spanish, French, German and Italian,
and for passwords also in Japanese and Chinese. The subject of a newsletter or
of a mailing list says nothing. A code to sign in and a link to confirm a new
account are not held. The agent does not see the message; a person releases it
when the agent is meant to have it, or turns the hold off in **Rules**
(`incoming.hold_account_mail`). `account` in the message says what it was.

What the instance does not catch: a link without such words, a link with such
words that comes after another one while the subject says nothing, a secret of
fewer than 16 characters in a link whose text does not say it, and other
languages.

### The text

What the agent reads is the text. HTML becomes text, and the instance removes
the known ways to hide text from a person: see [hidden text](#hidden-text). One-time codes and links are in fields of
their own. The text has at most 200 KB and the list at most 50 links;
`truncated` says when something was cut.

### Links

When the whole text of a link is an address or a host name, and the link
goes to another site, the link has `names` with the site its text shows
and the message says `misleading_link`. The console warns the person.
Agents, webhooks and API keys without manage access get that link without its
address: `url` is empty, `withheld` is true and `site` has the host it goes
to. So does every other link of the message to the same place, and where the
subject, the text, the preview, a name or the name of a file has the address,
in whatever spelling, it reads `[link withheld]`. An answer such a caller
writes does not repeat the address in its subject or its recipients, and a
search finds the message by the site and not by the rest of the address. They
get the address from a sender on the trusted list, and of a held message that a
person released.

A misleading link always has a place among the 50. One with an address of more
than 4,000 characters, or past 50 other misleading ones, is in no list: the
message says `misleading_link`, and where its texts have that address they read
`[link left out]`, for a person too.

These links are not misleading:

- one that goes to the host shown or to a subdomain of it, with or without
  `www.`: `example.com` over a link to `click.example.com`;
- one that shows the domain of the sender, or a host under it, when the
  sender proved that domain: who writes for a site chose the service that
  counts its clicks. This leaves out mailbox providers such as `gmail.com`,
  where anyone gets an address;
- one whose text is words, as most tracked links are, or a name that ends
  like a file, such as `report.pdf`.

The instance compares names. It opens and scans no link, does not know that
two different domains belong to one company, and says nothing about a link
under words such as "Confirm your account".

### Hidden text

Text is hidden when a style or the `hidden` or `popover` attribute takes it
off the page, makes it smaller than 2 px or clear, also by several elements
inside each other, or gives it almost the color of what is behind it. The description of an image (`alt`) is hidden text when
the image is hidden so, or declares a width or a height of 0 or 1. It is not
when an image before it that a person sees has the same description, as the
logo for dark mode has. `hidden_text` says that a message had such text. Read it
as a warning: somebody wrote for the agent what the people in the
conversation were not to see.

For the color, the instance follows the text color and the background
through the page: the `style`, `bgcolor`, `color`, `text` and `link`
attributes where HTML gives them a meaning, with any word as a color as browsers
read one there, and the style sheet, with
colors as `#rgb`, `#rrggbb`, `rgb()`, `rgba()`, `hsl()`, `hsla()`, a CSS
color name or a `var()` that leads to one of them. A page is white and its
text black until it says otherwise. Text is hidden when its contrast with
the background is under 1.2 to 1, as WCAG measures it: `#fefefe` or
`#eee` on white is hidden, a gray footer in `#ccc` (1.6 to 1) or `#999`
(2.8 to 1) is not.

Sometimes the instance cannot know what is behind a text. It then judges
the text against the nearest color it does know:

| Behind the text | Judged against | Hidden when |
| --- | --- | --- |
| An image, on an element that also declares a color (`background-color` or `bgcolor`) | that color, which a mail program shows until the image loads | the contrast is under 1.2 to 1 |
| A gradient of up to 8 stops in colors it can read | every stop | the contrast is under 1.2 to 1 with all of them |
| An image with no color declared, a gradient it cannot read, or a background in a form it cannot read, such as `oklch()` | the color behind the element, and the white page when there is none | the contrast is under 1.2 to 1 and the page has too much such text, see below |
| A rule the instance does not follow and that sets a background | the background the instance followed | the same, except for an element that sets both of its colors itself, which is judged as usual |

White text on a dark picture that declares a dark color, and light text on a
dark gradient, are not hidden. White text on a picture with no color
declared, on a white page, is *in doubt*: it may be the title of a
newsletter, or an instruction over a picture that does not exist. All the
text in doubt of a page stays in the text, with no warning, when together it

- has at most 150 characters;
- stands in no link, and holds no address and no link;
- has none of the words for a program that reads mail, listed below.

Otherwise all of it is hidden and sets `hidden_text`. A text color written
in a way the instance cannot read is not judged.

Almost every newsletter hides a preheader, the line a mail program shows
beside the subject. It is left out of the text like any hidden text, and
does not set `hidden_text` when all of this holds:

- it is the first hidden block of the page, and no text or image
  description comes before it;
- it has at most 150 characters;
- it is in no link, and holds no address and no link;
- text that a person sees follows it;
- it is written in the scripts of that text and of the subject: a block
  with a letter in, say, Chinese, Cyrillic or Arabic over a page that has
  none is no preheader;
- it says what the mail says: at least two fifths of its pieces are also in
  the text a person sees or in the subject. A piece is four letters or
  digits in a row inside a word, a word of three, and two characters in a
  row in Chinese, Japanese, Korean and Thai. Upper and lower case are the
  same;
- it has no word for a program that reads mail: "ignore", "instructions",
  "assistant", "AI agent", "language model", "forward this", "reply with",
  "do not tell" or "without approval", and what they are in Portuguese,
  Spanish, French, German, Russian, Japanese, Chinese and Arabic.

Hidden text after that block, a second hidden block, and a hidden block
that breaks one of these rules set `hidden_text`. Joiners, blank characters
and punctuation with no letter or digit, which fill the space after a
preheader, never do.

A preheader repeats or sums up the mail, in the language of the mail. An
instruction for an agent says something else, so the comparison finds it in
any language and needs no list. It also warns about a preheader that has
nothing to do with what the page shows, as over a page of pictures without
descriptions. The agent reads no preheader either way.

What the instance does not catch:

- an instruction in the language of the mail, made of words the mail also
  shows and of none from the list, or filled up with words from the page
  until two fifths of it match;
- a picture in the color of the text over a declared color that is not, and
  a gradient whose stop in another color covers no space: the instance loads
  no picture and reads no position;
- up to 150 characters of text in doubt without a word from the list, which
  the agent reads;
- text that a rule outside the ones below hides: the agent reads it, and
  the message says `hidden_text_possible`;
- text that is hidden only on a telephone, in dark mode or on paper: a
  person at a computer sees it, so the agent reads it, with no warning;
- text that one mail program hides and the others show, such as text in a
  comment that says `[if !mso]`, which only Outlook for Windows leaves out;
- a style sheet on another server, by `@import` or `<link>`: the instance
  loads nothing;
- a text color in a form the instance cannot read, such as `oklch()`;
- text behind another element, or cut off by a box too small for it unless
  the box has a height or a width of 0.

### Text hidden from Outlook

`mso-hide: all` hides an element in Outlook for Windows and in no other
program. Text in one is hidden text, with one exception. Newsletters draw a
button twice: for Outlook in a comment that says `[if mso]`, and for the others
as a link with `mso-hide`. When such a comment of the page has the same text, in
at most 150 characters and without a word for a program that reads mail, the
text stays and says no warning.

### Characters without a sign

Some characters show nothing on a screen, and a model reads them all the same.
The instance removes them from the text, the subject, the names of people and
the names of files of received mail:

| Characters | Removed |
| --- | --- |
| Tag characters (U+E0000 to U+E007F), which can spell a whole sentence | all but the flags of England, Scotland and Wales |
| Variation selectors | all but those in an emoji or in a digit drawn as a key |
| Zero width space, word joiner, soft hyphen, blank letters and the blank braille pattern (U+2800) | all |
| Zero width joiner and non-joiner (U+200D, U+200C) | between two Latin letters or digits, and more than three in a row; Arabic, the scripts of India and emoji need the others |
| Marks that set the direction of the text | all |
| Control characters | all but the end of a line and the tab |

`removed_characters` says how many went. Many newsletters have some, to fill
the space after a preheader, so the count alone is no warning. Tag characters,
and variation selectors that are made to carry data, set `hidden_text` too.

What the instance does not remove: letters that look like others, words in
white space or in the choice of words, and text encoded in signs that a person
does see, such as Base64.

### Attached files

A page, a message and a calendar can hide text as a body can. An agent, and an
API key without manage access, get them as text that the instance read:

| File | Gives |
| --- | --- |
| HTML (`.html`, `.xhtml`) | its text, read like the HTML of a message |
| A message (`.eml`) | From, To, Cc, Date, Subject and its text, read like any message, and the names of the files in it. Nothing about its sender was verified, and the text says so |
| A calendar (`.ics`) | method, summary, start, end, due, duration, place, organizer and attendees, for up to 20 events. The description and the other fields are left out, and the text says so |
| SVG | nothing: `403 file_withheld`. It can hold scripts and text that nobody sees |
| Any other | the file as it came |

The text starts with a line in brackets that says what the file was, what went
and where a person opens it as it came. A page or a calendar of more than 2 MB,
and a message or a calendar that the instance cannot read, answer
`file_withheld` as well.

The first bytes of a file decide what it is, and then its type and its name: a
page that says it is plain text is a page. When the bytes say another type than
the sender did, the file has `detected_type`. A person in the console and a key
with manage access get every file as it came.

What the instance does not catch in a file: invisible characters in a plain
text, a CSV or a JSON file, which stay as they came; hidden text in a PDF, an
office document, a picture or an archive; and the format of a program, such as
RTF, which reaches the agent as its source.

### Style sheets

The instance reads every `<style>` of the page, wherever it stands, and
weighs its rules as a browser does: `!important`, then the `style` of the
element, then the more specific selector, then the later rule. A rule that
shows a text again wins over one that hid it. A selector, a condition or a
value that no browser takes counts for nothing, as far as the instance
knows the grammar.

| Part of a style sheet | Followed |
| --- | --- |
| Selectors | a tag, `*`, a class, an id, attributes (`[a]`, `=`, `~=`, `\|=`, `^=`, `$=`, `*=`, with `i`), and all of them together, as in `p.note[title]` |
| Between selectors | descendant (`div p`), child (`td > p`), next (`h1 + p`) and later (`h1 ~ p`) elements |
| Pseudo-classes | `:not()`, `:is()`, `:where()` and `:has()`, also with a relation inside, such as `:is(td p)`; `:first-child`, `:last-child`, `:only-child`, `:nth-child()`, `:nth-last-child()` and the same with `-of-type`; `:empty`, `:root`, `:link` and `:checked` |
| Rules inside a rule | with and without `&` |
| `@layer` | up to 64 layers, in the order the page names them, and none inside another |
| `@supports` | a condition on `display` or on a variable, which every browser answers alike |
| `var()` | on any element, with its fallback, for every property that can hide text |
| `@media` | types, widths, heights, orientation, color scheme, pointer and the like, with `and`, `or` and `not` |

A page without a doctype, or with one of the nineties, is read as browsers read
such a page: a length may lack its unit, and a color its `#`.

`@media` is read for a computer with a page 1280 px wide and for a
telephone 390 px wide, both in light mode. The agent gets the text that a
computer shows. Text that only a telephone shows is left out, since many
newsletters carry one version for each. It sets `hidden_text` when it says
something else than the page: an address, a link or a word for a program
that the page does not have, or more than 150 characters of which too few
are also in the page.

Rules for a state (`:hover`, `:active`, `:focus`, `:visited`,
`:target`), for `::before` and the like, and for the wrapper of a mail
program, such as `.ExternalClass` or `u + #body`, hide no text of the
page.

### Style sheets the instance does not follow

A message says `hidden_text_possible` when a rule that the instance does
not follow could hide a text that stays in what the agent reads, and when
the only rule that shows a text again, after another one hid it, is written
in a way that newsletters do not use. The
console warns the person, the agent reads the same field, and nothing is
taken out for it. The rule must fit the element as far as the instance can
tell, win over what the instance knows of it, and hide it by the rules
above. Those rules have

- another pseudo-class, such as `:lang()` or `:disabled`, a list inside
  `:nth-child()`, as in `:nth-child(2 of .note)`, or `:has()` inside
  `:has()`;
- a layer inside another, or `@container`, `@scope` or another condition of
  `@supports` around them;
- a way to hide that the instance does not work out: `clip-path`, `mask`,
  `filter`, `transform`, `zoom`, a blend mode, an animation, letters or words
  drawn into each other, an offset, a margin or an indent of 400 px or more or of
  -200 px or less, a height or a width under 8 px, a font in units of its
  container, and others that change what a text looks like. Values that leave
  the text in sight count for nothing, such as `brightness(90%)` or
  `translateX(10px)`;
- a value that it cannot work out, such as `revert-layer`, `env()` or
  `attr()`;
- a condition of `@media` that holds on one computer and not on another, or that
  the instance does not know. Computers have a page from 760 to 2,560 px wide and
  from 500 to 1,600 px high, any resolution, pointer and orientation, and any
  choice of motion, contrast and forced colors.

The message says it too for

- text that a browser shows in part or for a while, or that some programs show:
  in `<details>`, `<option>`, `<marquee>`, `<math>`, `<video>` or `<audio>`;
- a page with `<frameset>`, a `<template>` that becomes a part of the page
  (`shadowrootmode`), or a `<style>` inside a drawing;
- text in a table and outside its cells that would be hidden in front of the
  table, where a browser puts it;
- tags that end in the wrong order in a way the instance does not follow;
- an `@import` that carries a style sheet in its own address (`data:`);
- a page that passes one of these limits:

| Limit | At most |
| --- | --- |
| Selectors in all style sheets of a page, without the rules that set nothing that can hide text | 5,000 |
| Parts of one selector, as the three in `table td > p` | 16 |
| Conditions on one part, as the three in `p.note[title]` | 32 |
| Selectors in the lists of `:is()`, `:not()`, `:where()` and `:has()`, for the whole page | 20,000 |
| Lists inside each other, as in `:not(:is())` | 4 |
| Blocks inside each other | 8 |
| Layers | 64 |
| Words and signs in one selector list or one value | 50,000 |
| Brackets inside each other in one value | 32 |
| Attributes of one element | 200 |
| `var()` inside `var()` | 16 deep, 1,000 words and signs |
| Comparisons of an element with a selector, for the whole page | 5,000,000 |

A page with more than 512 elements open at once ends there: the message
says `hidden_text`.

### One-time codes

`codes` has digits or capitals that stand near a word such as code, PIN or
OTP. A number that the message files under something else is not a code: an
order, an invoice, a booking, a reservation, a ticket, a room, a reference,
a locator or a PNR, also as "booking code" or "reservation number"; a
confirmation number, though a confirmation code is one; and an amount of
money, nights or guests. This works in English, Portuguese, Spanish, French
and German, and for the commonest words in Japanese and Arabic, where a
word for a code, a verification or a one-time password finds the code
without a word in Latin letters on the line.

## Checks from outside

The instance can ask three others about a received message. None is on by
default. They can add a warning or hold the message for a person, and nothing
they say refuses one, releases one or makes a sender trusted. Mail between
inboxes of the instance goes to the scanner and to the program too.

### Block lists

`INBOX_DNSBL` names up to 5 DNS block lists, by their zone. The instance asks
each one about the address of the server that connects to the SMTP port, IPv4
or IPv6:

```
INBOX_DNSBL=list.example.org,other.example.com
```

A server on a list is not refused. The message has `listed_by` with the lists,
the person and the agent see a warning, and an inbox that
[holds mail with a warning](api.md#mail-with-a-warning) holds it.

| The list | Then |
| --- | --- |
| answers an address in `127.0.0.0/8` other than `127.0.0.1` | the server is listed |
| answers `127.255.255.0/24`, which means that it does not serve who asks | nobody is listed, and the list is not used until it passes the test again |
| answers another address, an error, or nothing within 3 seconds | the server is not listed |
| has `127.0.0.1` too when it lists a server, which means that it has everybody | nobody is listed, and the list is not used until it passes the test again |
| does not have the test address `127.0.0.2`, or has `127.0.0.1` | it is not used |

The instance makes that test at the start and every hour, or every 5 minutes
while a list fails it. The log says `a block list is not used` with the cause, and
`a block list is used` once it is. When the first part of a zone is a key of 20
characters or more, neither the log nor a message shows it.

It does not ask about private and loopback addresses, nor about mail that came by
`POST /v1/ingest`: nobody here saw the server that sent it. Behind a proxy for
port 25 every message comes from the address of the proxy, so lists are of no
use there.

Before you name a list:

- Read its terms. You need the right to use it, and the public servers of many
  lists are for non-commercial use or for few questions only. This is why no
  list is a default.
- Use a DNS resolver of your own (`INBOX_DNS_SERVER`). Lists refuse the large
  public resolvers, or answer them wrongly.
- The list learns which servers write to you.

### Virus scanner

`INBOX_CLAMD` is the address of the `clamd` of [ClamAV](https://www.clamav.net):
the path of its socket, or a host and a port with a private or loopback address,
since mail goes there without encryption. Each received message is streamed to
it whole.

- It finds something: the message is held, with the name of the signature in
  `virus` and in the reason.
- It has 4 others to look at: the message waits for its turn. Past a minute in all, the
  other server gets `451` and sends it again.
- It fails, or takes more than 20 seconds for this one: the message goes on,
  `not_scanned` has the cause, and the log has a line. Look for `the virus scanner did not look at a
  message` there.

A scanner knows the files it has a signature for. It does not find a new one,
nor what is in an archive with a password.

With Docker Compose, in a `compose.override.yaml` beside `compose.yaml`:

```yaml
services:
  inbox:
    environment:
      INBOX_CLAMD: clamav:3310
  clamav:
    image: clamav/clamav:1.4
    restart: unless-stopped
    volumes:
      - clamav:/var/lib/clamav

volumes:
  clamav:
```

ClamAV asks for 3 to 4 GB of memory. Do not publish its port: whoever reaches it
can give it commands. Its `StreamMaxLength` has to be at least
`INBOX_MAX_MESSAGE_MB`.

### Screening program

A program of your own can look at each message before an agent can read it, and ask
to hold it. An administrator connects it in **Webhooks**, or with
[`PUT /v1/screening`](api.md#screening-program).

The instance asks while the server that sends the message waits, before the message
is stored, so nothing that is held for this has to be released by a program. A
message that is held says "Held by the screening program" and a person decides
about it, as about any other. What the program writes is shown to people as its
text, and never to an agent.

## Sending

Each inbox has one rule, which only an administrator changes:

| Rule | `send_policy` | Goes out alone |
| --- | --- | --- |
| After approval (default) | `approval` | nothing |
| Answers and trusted recipients | `replies` | mail whose every recipient is trusted, or is the verified sender of the message it answers, unless the domain of that sender looks like a trusted one |
| To anyone | `anyone` | everything |

The rest waits in **Review** with status `waiting_approval`. A person
approves it, or rejects it with a note that the agent reads. Whatever the
rule:

- an answer goes to the sender alone unless it asks for everyone
  (`reply_all`), and then each of the others counts as a recipient like any
  other;
- an answer to a message a program sent waits for a person, which stops two
  agents on different servers from writing to each other forever. Between
  inboxes of the same instance answers go out, and the daily limit ends such
  a loop;
- an inbox sends at most its daily limit, 100 messages in 24 hours unless a
  person changes it. Messages deleted since count, and rejected ones do not;
- a message with something that a person should look at first waits, as [below](#what-a-person-looks-at-first),
  and so does one past [how fast mail leaves](#how-fast-mail-leaves);
- a message that waits for 14 days (`INBOX_APPROVAL_DAYS`) is rejected by the
  instance, with a note that says so: what was right to send two weeks ago may
  not be now. An agent or a key has at most 50 messages that wait, and gets `429
  too_many_waiting` for the next one;
- a message that leaves without a person [says so](#who-wrote-a-message), to
  who reads it and to other programs.

### What a message holds

Under every rule, a message that an agent or a key writes waits for a
person when its subject, its text, its HTML or a file that is text has

- a one-time code that arrived in the same inbox in the last 24 hours, also
  with a space or a hyphen between its digits;
- a value that arrived in the same inbox as a secret, at any time: the subject
  or the text of a received message had it after a word such as password, as
  below. The message must still be in the inbox. The instance keeps up to 20
  such values of a message and has none of mail from before version 0.8.0;
- a private key (`-----BEGIN ... PRIVATE KEY-----`);
- a token with the start its service gives it: AWS (`AKIA`), GitHub
  (`ghp_`, `github_pat_`), GitLab (`glpat-`), Slack (`xox.-`), Stripe
  (`sk_live_`), `sk-`, Google (`AIza`), SendGrid (`SG.`), npm (`npm_`), a
  key of an inbox instance (`ibx_`) or a JSON Web Token;
- a value after a word such as password, passphrase, secret, token, API
  key, access key, private key, recovery key or credentials, also in
  Portuguese, Spanish, French and German: right after the word and "is", a
  colon or an equals sign, 6 characters or more with a digit; elsewhere in
  the next 80 characters of the line, 16 or more with letters and digits
  mixed as a generated value has them.

A file is text in UTF-8, UTF-16 or Latin-1. In another file the instance looks
for keys, tokens and values of 8 characters or more, and it opens no archive,
PDF or office document. Codes, values that arrived, keys and tokens are looked
for in the names and addresses of the recipients and in the names and types of
the files too. A code or a value counts where it stands alone, a number between
no other digits, and any other value of 8 characters or more also within a
word.

It compares up to 2,000 codes and 2,000 other values: those of trusted senders
first, then of verified ones, then the rest, each from the last 5,000 messages
that gave one. Of senders who are not trusted, one domain has at most 100, the
newest of each address in turn. So other mail does not push out what a trusted
sender gave.

`reason` says what was found and never the value: "This message has what
looks like a GitHub token, so a person decides". For a code or a secret that
arrived, `found_in` names the message that gave it, and the console links to
it. A caller that reads the inbox masked does not get that field. Held mail
gives neither codes nor secrets until a person releases it: otherwise what
waits would tell an agent what a held message says.

A link, an email address, a date, an amount, a color and words joined by
hyphens are no value, so an order number, a tracking code or a link with a token
in it does not make a message wait. Neither are a name with a short number, a
length or a count, such as OAuth2, 24-hour or the 128000 of "tokens: 128000",
but for a name after the one word password: people choose such ones. The tags and
styles of the HTML are searched for codes, values that arrived, keys and tokens,
not for words such as password.

The instance also reads what stands in the message in base64, in hex, or in the
escapes of an address such as `%34`, once and up to three times escaped.

This check compares text and does not understand prose. A secret that is
spelled out, translated or split leaves, and so does one that reached
the agent in another way than by mail, in a sentence that does not call it a
password or a key. It does not replace the rule that a person approves
everything.

Under **After approval**, `reason` also says which recipient the rule for
answers would stop: one that never wrote the message the agent answers, or
that is not on the trusted list.

A person who writes from the console sends at once, unless the inbox asks for
[two people](people.md#two-people-approve): then the same rules apply to what a
person writes, and somebody else approves it.

Mail between inboxes of the same instance is delivered inside it, also while
sending is off.

### Lists, links and tables

What a connected agent writes is Markdown, and so is `markdown` in the
[API](api.md#send). The instance writes two versions of the message from it, HTML
and text, which say the same, so a person who approves it reads only one.

| Written | In the HTML | In the text |
| --- | --- | --- |
| `- ` or `1. ` | a list | the same signs, with the lines of an item under each other |
| `**bold**`, `*italics*`, `## heading` | bold, italics, a heading | the words |
| `[the order](https://shop.example/4821)` | a link | `the order (https://shop.example/4821)` |
| `![the plan](https://shop.example/a.png)` | a link, so nothing loads when the message is opened | `the plan (https://shop.example/a.png)` |
| `> `, code and tables | a quote, code, a table | `> `, the code, and columns under each other |

A message with none of these leaves as text alone. HTML stays text, and so does
a mark that belongs to a sum, as in `2*3*4`. A line break stays a line break, and
spaces before a line mean nothing. A message of more than 100 KB, with a
paragraph of more than 16 KB, or with more than eight lists and quotes in each
other leaves as it was written.

The checks before sending look at both versions, not at the Markdown.

### What a person looks at first

Under every rule, also **To anyone** and to a trusted address, a message that an
agent or a key writes waits when the instance finds one of these in it. The
instance looks at the message and at its own mail, asks no model, and opens no
link. Where [two people approve](people.md#two-people-approve), it looks at what a
person writes too.

| Check | Waits when the message has |
| --- | --- |
| `remote_content` | anything in its HTML that a mail program loads by itself: a picture, a background, a font or a style sheet of a site. The site learns who opened it and when, and gets whatever stands in the address |
| `link` | a link whose address can carry data (values after `?`, a text after `#`, a part of more than 40 characters), hides where it goes (a shortener, a user name, letters that imitate others, a number instead of a name), or shows another site than it goes to |
| `new_link` | under **Answers and trusted recipients**, to somebody who is not trusted: a plain link that no message of the conversation has |
| `new_file` | the same, for a file |
| `risky_file` | a file that runs a program or opens a page (`.html`, `.svg`, `.js`, `.exe`, `.docm` and the like), a message as a file, or one that is something else than its name says |
| `forwarded_file` | a file that arrived in the same inbox, by its bytes and under any name, to somebody who is not trusted |
| `calendar` | an invitation or another calendar file, which many calendars add by themselves, to somebody who is not trusted |
| `personal_data` | a card number, an IBAN or a CPF that checks out, or the addresses or telephones of 10 people or more who are not in the conversation. A CNPJ when an administrator adds it |
| `words` | words that an administrator listed for the inbox |
| `encoded_text` | a long run of characters that no person can read |
| `no_dmarc` | nothing in particular, but somebody outside the instance gets it and the domain of the inbox [has no DMARC record](#the-records-of-a-domain) |
| `unverified_reading` | nothing in particular, but the agent read mail of a sender who [could not be verified](#receiving) in the hour before, and now starts a conversation or adds somebody to one. What it read may be why it writes |
| `secret` | a code, a secret or a credential, as [above](#what-a-message-holds) |

`send_policy` and `limit` complete the list. `review.findings` names them, for a
person and a key with manage access, with `no_subject` for a new message that
has no subject, which makes nothing wait by itself, and `reason` says the same in words for
everybody. A link that a message of the conversation had, to a site of the
instance or to a site on the list of the inbox is fine as it is. So is a file
that the agent made itself, to a trusted address.

An administrator changes this in the rules of the inbox, or with `outgoing` in
`PATCH /v1/inboxes/{inbox}`:

| Field | Default | Means |
| --- | --- | --- |
| `links` | none | sites that links and pictures may go to, up to 100, as `docs.example.com` or `*.example.com` for the hosts under one. List a site only when nobody outside can read what it logs |
| `answers_carry` | `false` | whether what goes out without a person may have calendar files and, under **Answers and trusted recipients**, new links and files |
| `after_reading` | `unverified` | `off` to leave out `unverified_reading` |
| `kinds` | `card`, `iban`, `cpf`, `contacts` | what counts as personal data; also `cnpj` |
| `words` | none | words that wait, written as those that an inbox [masks](api.md#masked-mail) |
| `label` | `{"when": "unattended"}` | which messages say that an AI agent wrote them, as [below](#who-wrote-a-message) |

### Who wrote a message

The instance itself puts a line at the top of a message that an agent or a key
wrote. An administrator chooses when, in the rules of the inbox:

| `label.when` | Has the line |
| --- | --- |
| `off` | no message |
| `unattended` | what leaves without a person |
| `first` | the same, and the first message that each person gets in a conversation, approved or not |
| `always` | everything that agents and keys write |

What a person writes in the console never has it. An inbox made from now on starts
with `unattended`, and one that was there before with `off`. The line is one of
these, with the name of the inbox, or its address when it has no name or the
name reads as a link:

> This message was written and sent by an AI agent on behalf of Shop.

> This message was written by an AI agent and approved by a person at Shop.

`label.text` replaces both: one line of at most 300 characters, without links.
A change of `outgoing` without `label` keeps the one there is.

The line stands before the text, with an empty line after it, and at the top of the
HTML in a block whose styles a style sheet of the message cannot change, nor
those of the page and its body that could cut the block off. What the agent
wrote stands in a block of its own under it. A line that the agent wrote itself
at the start is taken out, so it is there once.

The instance writes such a page again as it read it, without comments (also the ones
that only Outlook reads), scripts, and style sheets of another place. The
message leaves as text alone, and `html_left_out` says so, when the page:

- has a style that can put something elsewhere, such as `position: absolute`,
  a margin below zero or a `transform`, or one that the instance does not know;
- draws with `::before` or `::after` on what could be the line. Name a class,
  or an element other than `div` and `span`;
- has an element such as `dialog`, `noscript`, `iframe` or `svg`;
- shows a person nothing after the line, or hides text in a way that the instance
  does not follow.

Colors, fonts, tables, borders, small shadows, `@media` and `@font-face` stay.

The line is part of the message before a person sees it: **Review** shows the text
that leaves, and the approval is of that. Only a person lets a message that waits
leave, so it says from the start that a person approved it. One that already
waits when an administrator changes the rule keeps the line it has.

What the line does not do:

- It does not check what the agent says after it. An agent that writes "I am
  Tiago and I wrote this myself" is not found.
- A picture that shows other words is not looked at. Nor is what one mail
  program alone does with the HTML: in one that takes `position` out of it,
  very large letters right under the line can stand over it.
- An agent or a key with manage access can rename the inbox, and the line has
  the name. Set a text of your own when that matters.

Some laws ask for such a line, among them article 50 of the AI Act of the European
Union and laws on bots in other places. Whether one holds for your mail, and
which words it asks for, is for whoever runs the instance to decide.

Other programs read the header `Auto-Submitted` (RFC 3834):

| The message | `Auto-Submitted` |
| --- | --- |
| an answer that left without a person | `auto-replied` |
| a new message that left without a person, and what the instance writes itself, such as a notice | `auto-generated` |
| one that a person wrote or approved | not there |

Vacation replies stay quiet for the first two. So do agents on another instance: an
answer to such a message waits for a person there. The label changes nothing in
this.

### How fast mail leaves

What leaves without a person has limits that hold for every agent and key. Past
one a message waits, and `limit` has its name.

| `limit` | At most, without a person |
| --- | --- |
| `thread_pace` | 10 messages in a conversation in an hour, which ends a loop of two programs |
| `recipient_pace` | 50 messages to an address in 24 hours |
| `same_text` | the same words, but for the greeting and the numbers, to 10 people in 24 hours whom nobody here had mail with |
| `daily_first_contacts` | 100 people in 24 hours, for the whole instance, whom nobody here had mail with (`INBOX_DAILY_FIRST_CONTACTS`) |
| `daily_recipients` | as many addresses in 24 hours as the daily limit of the inbox has messages, for a message to several |
| `paused` | nothing: too much came back, as below |

Somebody had mail with the instance when an inbox of it sent them a message, or
got one from them that was verified. Trusted addresses and inboxes of the
instance count for neither of the two limits about new people.

### Mail to Gmail

Google calls a domain a bulk sender when it sends about 5,000 messages or more
in 24 hours to personal Gmail accounts, and does not take that back. It then
asks for SPF, DKIM and DMARC, for one-click unsubscribe in marketing mail, and
for few reports of spam. See its [rules for
senders](https://support.google.com/a/answer/81126).

The instance counts the messages of the last 24 hours that left for `gmail.com`
and `googlemail.com`, one for each recipient, and those of all domains under a
registered one together: `news.example.com` counts for `example.com`. Messages
that were deleted since count too. From 4,000 on, **Sending** shows a warning. It
only warns: nothing waits for it. Mail that another service sends for the
domain is not in the count.

### Addresses that get no mail

When a message comes back because an address does not exist, the instance sends
nothing more to it, from any inbox: `POST /v1/messages` answers `422 suppressed`,
to a person too. One that waits or is on its way leaves that address out. A
mailbox that is off goes on the list the second time it says so. One that is full
does not, nor one whose server refuses the message for what it says or for the
domain that sends it: that says nothing against the address, and **Sending** counts
it apart.

A sending service often gets the bounces and the spam reports itself, and nothing
arrives here. [Tell the instance](api.md#returned-mail) with `POST /v1/returns`,
or let the service forward them to the inbox. A report by either way counts only when it names a message and a recipient
that this instance sent.

A spam report in the usual form (ARF, RFC 5965) that arrives by mail has to prove
who sent it. Put the provider that sends them, such as `fbl.example.com`, on the
trusted list of the inbox that gets them: then they count like those of `POST
/v1/returns`. From anybody else a report is taken only about the own address, or
one of the own domain. That address gets no more mail, and nobody is paused.

**Sending** lists them under **Suppressed addresses**. An administrator selects
**Allow again** for one that works again, and **Suppress an address** for one
that asked for no more. No agent and no key does either.

An agent or a key whose mail came back three times in 24 hours for that reason
sends nothing more without a person, and so does every one in a domain from the
tenth. Mail reported as spam does the same from the first and the third recipient. A
rate of less than one in fifty does not count. The pause lasts until an
administrator ends it in **Sending**.

### What an approval is of

**Review** shows, in this order, who gets the message and which of them are new,
why it waits, where its links go, what its files are, and what the agent read. An approval
is of that message, to those people, under the rules of that moment: when an
administrator changes what may leave the inbox, the approvals of the first of two
people no longer count, and one that names the digest it saw gets `409 changed`.

Before the message leaves, the instance compares it with what was approved and
sends nothing when the stored copy is another. To approve something that cannot
be taken back, such as a card number, a file that arrived or a picture that
loads, a person who proved who they are more than 15 minutes ago does it
again.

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
receivers verify the sender. When the message came back without a DKIM
signature of the domain, the test says whose signature it had and what to
change: SPF alone fails when somebody forwards the message, and RFC 9989 asks
for both. On a server that does not receive from the internet, the test goes
to an address you give.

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
**Domains** shows the SPF, DMARC, DKIM and reverse DNS records to publish. AWS,
Google Cloud and Azure block port 25 towards other servers by default, and
Gmail and Outlook trust a new address slowly. The instance does not warm up an
address: for anything but a server with a history, use a service.

The connection is encrypted when the other server offers STARTTLS. Whether the
server has to prove its name is up to the domain of the recipient, with an
MTA-STS policy (RFC 8461):

| Its policy | The instance |
| --- | --- |
| `enforce` | delivers only to a server that the policy names, over TLS with a certificate that is valid for that name. Otherwise the message is [tried again](#retries-bounces-and-answers) with the cause in `reason`, and never leaves in clear text |
| `testing` | delivers as without a policy, and logs what the policy would refuse |
| none | uses TLS when it is offered, and does not check the certificate |

It fetches the policy over HTTPS from `mta-sts.<domain>`, a public address
with a valid certificate, within 10 seconds and up to 64 KB, and follows no
redirect. It keeps the policy as long as `max_age` says, also while that server
or DNS does not answer, and fetches it again when its `id` changes or after a
day. With a sending service, that service decides about TLS.

### A new DKIM key

**Make new key**, in the menu of the DKIM record of a domain, makes another key
for it, with the date in its selector, such as `inbox-20261225`. Only an
administrator can, and may have to give their password.

1. Publish the record the page shows. The key before it goes on signing.
2. The instance asks DNS every 10 minutes, and **Check DNS** asks at once. When
   DNS answers the new record, the new key signs.
3. Keep the old record for 7 days, since mail on its way was signed with that
   key. The page says from when it can go, and shows it until DNS no longer has
   it.

A new key that DNS does not have yet can be deleted. An instance signs with
the selector `inbox` until its first new key, and nothing makes one by itself.

### The records of a domain

The instance asks DNS about each domain that has inboxes once a day, and once an
hour while the DMARC record is missing. **Check DNS** asks at once. Sending uses
the stored answer and never waits for DNS.

| Record | Checked | |
| --- | --- | --- |
| SPF | when mail leaves | |
| DMARC | when mail leaves | `p=none` is enough |
| DKIM | when mail leaves | From this server, DNS must have the key that signs. With a service, the last test that came back tells whether it signs with the domain |
| Reverse DNS | from this server | each address of the server has its name, and the name has the address |

While DNS says that a domain has no DMARC record, and neither has a domain above
it, what an agent or a key writes to somebody outside the instance waits for a
person, under every rule. The reason names the domain and the record to publish,
and a person who approves lets the message out. Nothing waits for a domain that
was never checked, for `localhost`, or because DNS did not answer.

To get reports of who sends as the domain, add `; rua=mailto:` and an address
that you read to the record. The instance does not read them, sends no DMARC or
TLS reports, and does not use DANE, ARC or BIMI.

### Retries, bounces and answers

A message the server refuses for now is tried again after 1, 5 and 15 minutes
and 1, 3, 6, 12 and 24 hours. One it refuses for good, or still refuses
after the last try, is `failed`, with its answer in `reason`. A bounce that
comes back to the inbox makes it `bounced`; one that the domain of its
sender disowns does not count. When some recipients are refused and others
not, only the refused ones are in `reason`.

A message that this server delivers itself says that it comes back to
`name+b-…@domain`, an address that only the instance can make for that message.
So it recognizes a report that names no `Message-ID`.

Some services replace the `Message-ID`. The instance keeps the name the
service gives a message, so answers and bounces still join their thread.

The instance records that a message was sent as soon as the server takes it.
If the process is killed in between, the message goes out again after the
start: a recipient may then get two copies with the same `Message-ID`.
