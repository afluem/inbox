# People

Who logs in to the console, and what each may do. The first account, which
the setup code creates, is an administrator. **People** in the console, for
administrators, invites the others.

## Roles

| | Reader | Approver | Administrator |
| --- | --- | --- | --- |
| Reads mail, also what is held, with nothing masked | yes | yes | yes |
| Writes messages, which leave at once | | yes | yes |
| Approves and rejects what agents write | | yes | yes |
| Releases held mail, and deletes it | | yes | yes |
| Creates inboxes, changes their rules, deletes them and other mail | | | yes |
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

## Forgotten password

**Password link**, in the menu of a person, makes a link with which they
choose a new password. It works once, for 24 hours, and using it logs the
person out everywhere else. The instance does not mail it. When nobody can
log in, the server sets a password:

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

## Two people and one message

The first decision counts. The second person gets `409`, and reads who
approved, rejected or released the message before them.
