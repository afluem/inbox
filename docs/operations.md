# Operations

## Backup

```
inbox backup /backups/inbox-2026-12-23.tar.gz
```

It is consistent while the instance runs, and holds the database, every
message, the key and the certificate: keep it private. In a container, write
it to the volume or to a mounted directory:

```
docker compose exec inbox inbox backup /data/inbox-2026-12-23.tar.gz
docker compose cp inbox:/data/inbox-2026-12-23.tar.gz .
```

To restore, extract the archive into an empty data directory, with the
instance stopped, and start it.

## Upgrade

Replace the binary or the image tag and start it again. The database is
brought up to date at the start, and an older version refuses a newer
database, so make a backup before. Senders try again while it is down.

## Password

An administrator makes a [link](people.md#lost-password-or-passkey) with which
somebody chooses a new password. When no administrator can log in, this sets one
and removes the passkeys of the account:

```
inbox reset-password ana@example.com
```

## Size

Measured on an Apple laptop with mail over SMTP, real DNS and every message
synced to disk; measure on your own server before relying on it:

| | |
| --- | --- |
| Memory with nothing to do | 48 MB |
| Memory while it received 2,800 messages | 78 MB |
| Memory while 20 agents sent a file of 10 MB at once | 263 MB |
| Messages a second, received and stored | 99 |
| Binary | 20 MB |

In a database with 500,000 messages, 100,000 of them in one inbox:

| | |
| --- | --- |
| A page of the messages or threads of an inbox | under 1 ms |
| A search for a word in 98% of the messages | 33 ms |
| A search for one letter | 0.35 s |
| Deleting the inbox with 100,000 messages | 26 s; other writes wait 0.8 s at most |

Each message takes its compressed size on disk, plus its text and the
search index in the database. `INBOX_RETENTION_DAYS` limits the growth.

A slow DNS server delays each message, for at most 15 seconds. Run a
resolver on the machine if yours is far.

## Limits

They are fixed, except where a setting is named.

| | |
| --- | --- |
| Message received | 25 MB (`INBOX_MAX_MESSAGE_MB`), 1,000 header fields |
| Message sent | 50 recipients, 500 KB of text, 1 MB of HTML, 10 MB of attachments |
| Sent by an inbox | 100 in 24 hours, until a person changes it |
| SMTP connections | 200, and 10 from one address |
| Messages on an SMTP connection | 100, with 100 recipients each |
| Messages read at once | 4; others wait on disk |
| Requests with more than 1 MB of JSON at once | 2; others wait |
| Messages sent to the relay at once | 4 |
| Tries of a notice | 8 in 24 hours, apart from other mail |
| Text file that is masked for an agent | 5 MB |
| Webhook events at once | 32, and 4 to one endpoint |
| Passwords tried | 5 in a row, then one every 12 seconds, from one address |
| Passkeys of a person | 20 |
| OAuth clients nobody allowed | 1,000, each for a day |
| Log of webhook events | 7 days |
| Events that wait for a webhook that is off | 7 days |
| Session of a person | 14 days |
| Link to join | 7 days, once |
| Link to choose a password | 24 hours, once |

## Stop

On `SIGTERM` the instance takes no new connections, answers the waits that
are open with `timed_out` and their cursor, and gives a message that is on
its way to the relay 10 seconds. It ends within 30 seconds, which is the time
`compose.yaml` and the systemd unit give it.

When the disk is full, SMTP answers `451` and senders try again, and the
result of a sent message or event is stored as soon as there is room.

## Logs and health

The log goes to standard error. `/healthz` answers `ok` while the database
answers, without a password, also on port 80.

The container checks it every 30 seconds.
