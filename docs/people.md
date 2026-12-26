# People

Who logs in to the console, and what each may do. The first account, which
the setup code creates, is an administrator. **People** in the console, for
administrators, invites the others.

## Roles

| | Reader | Approver | Administrator |
| --- | --- | --- | --- |
| Reads mail, also what is held, with nothing masked | yes | yes | yes |
| Writes messages, which leave at once unless [two people approve](#two-people-approve) | | yes | yes |
| Approves and rejects what agents write | | yes | yes |
| Releases held mail, and deletes it | | yes | yes |
| Creates inboxes, changes their rules, deletes them and other mail | | | yes |
| Gets an email when mail waits, once they turn it on | | yes | yes |
| Agents, API keys, webhooks, domains, sending, activity, people | | | yes |

A reader and an approver see every inbox, or only the ones an administrator
chooses: for any other, the console and the API answer as if it did not
exist. An administrator sees every inbox, since one who changes what people
may do could lift a limit of their own.

A change takes effect at once, also for a request that is on its way. The instance always keeps an
administrator: the last one cannot be removed or get another role.

## Invite

**Invite** makes a link for one email address. It works once, for 7 days,
and whoever opens it chooses a password and is logged in. When the instance
sends mail, it also mails the link; the console shows it in any case, to send
some other way. The link is shown once. Inviting the same address again
makes a new link and ends the earlier one.

The link is the proof: who has it joins, so send it to that person alone. An
address on a domain of the instance is refused, because agents may read the
mail that arrives there, and one could join with it. For the same reason
nobody gets an inbox at `notices@` the hostname of the instance, which
invitations come from and return to. An instance that has one from an earlier
version does not mail invitations.

## Passkeys

In **Settings**, a person adds a passkey: a fingerprint, a face, the PIN of a
device or a security key, kept by the device or a password manager. From then
on it logs them in without a password, and the password alone does not log
them in any more. A page that imitates the console may learn a password and
still not get in: a browser offers a passkey only at the address it was made
for.

Adding one asks for the password, so that somebody who finds a browser logged
in cannot, and the first one logs the person out everywhere else. **People**
shows who has one. Without any left, the password alone logs the person in
again, unless [everyone needs one](#ask-everyone-for-a-passkey).

Browsers have passkeys at an address with `https` and a name, and at
`localhost`. They belong to the host of `INBOX_PUBLIC_URL`: when that changes,
the earlier ones do not count, passwords log in, and people add new ones. They
count again when the host changes back.

**Settings** also changes the password, which asks for the current one, and
logs out the other browsers.

### Ask everyone for a passkey

An administrator who has a passkey ticks **Everyone needs one**, beside
**Passkeys** in **Settings**, and confirms it. It holds at once, for administrators too: a person without
one, logged in or not, sees a page to add it and nothing else, and the API
answers `403 add_passkey` to everything but their own account. Who joins later
adds one after they choose a password, and nobody deletes their last one. API
keys and agents are not people, and go on as before.

It asks for a passkey at the address of the instance now. When the host of
`INBOX_PUBLIC_URL` changes, everyone adds a new one. At an address where browsers
have none, nobody gets in, and the log says so when the instance starts: set
`INBOX_PUBLIC_URL` to an address with `https` and a name, or for a moment to one
on `localhost`, add a passkey there and turn the rule off.

## Confirm it is you

A change that lets somebody in, or sends mail another way, asks for the
password or a passkey when the login was more than 15 minutes ago: inviting, a
password link, more access for a person, an API key, an agent, a webhook,
sending, deleting a passkey, whether everyone needs one, and the rules of an
inbox where [two people approve](#two-people-approve). So does approving a message
with something that [cannot be taken back](mail.md#what-an-approval-is-of).

## Notices

An approver or an administrator turns on **Email me when mail waits**, in
**Settings**: the instance writes to them when a message starts to wait for
approval or is held in an inbox they see. A [notice](api.md#notices) says which
inbox, why and how much waits, and nothing of the message itself. Each person
gets their own mail, and gets none about an inbox they do not see any more or
once they only read.

## Lost password or passkey

**New password link**, in the menu of a person, makes a link with which they
choose a new password. It works once, for 24 hours, and using it removes their
passkeys and logs them out everywhere else. The instance does not mail it.
Whoever has the link can log in as that person, so give it to them in person or
in a channel you trust. When no administrator can log in, the server sets a
password, with the same effect:

```
inbox reset-password ana@example.com
```

## Remove

Removing a person logs them out at once and ends the links they made that
nobody used. An administrator who gets another role stays logged in with that
role, and their links end too. What a person approved, wrote and changed keeps
their address, in the history of each message and in **Activity**.

The agents they connected and the API keys they created keep working, since
others may depend on them. Whoever saw the secret of a key can still use it:
delete the keys that person created, in **API keys**, when that matters.

## Two people approve

For an inbox that writes about payments, contracts or accounts, an
administrator turns on **Two people approve each message** in its **Rules**. What waits
there leaves after two different people approve it:

- The rule under **Sends** still decides what waits. Under **After approval**
  that is every message, and under **To anyone** only one with [something to look
  at first](mail.md#what-a-person-looks-at-first) or that passes a limit.
- What a person writes waits where a message of an agent would, and who writes
  it counts as the first of the two.
- One person is enough to reject a message, also one that somebody approved or
  that they wrote themselves.
- An approval counts while its person may approve in the inbox. When they are
  removed, get another role or other inboxes, or lack the
  [passkey](#ask-everyone-for-a-passkey) that everyone needs, the message needs
  somebody else. Their approval is gone when they [choose a new
  password](#lost-password-or-passkey) with a link, and when an administrator
  changes what may leave the inbox: an approval is [of the rules of its
  moment](mail.md#what-an-approval-is-of).
- Releasing held mail takes one person, since it lets nothing out.

**Review** shows how many approved a message, and its history who and when. The
rule takes two people who can approve in the inbox, and applies at once to what
already waits. When only one of them is left, messages wait until another joins
or an administrator changes the rule, which asks for their password. An inbox
that is deleted and made again keeps the rule. **Activity** has each of these
changes. The [limits](api.md#limits-of-a-key-or-an-agent) of an agent or a key are not a rule of the inbox: an
administrator changes them without their password.

## Two people and one message

The first decision counts, or the second approval where [two people
approve](#two-people-approve). Who comes later gets `409`, and reads who
approved, rejected or released the message before them.
