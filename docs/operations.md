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
[Compatibility](compatibility.md) says what a new version keeps.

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
resolver on the machine if yours is far. The [checks from
outside](mail.md#checks-from-outside), when you turn them on, come on top: up to 3
seconds for the block lists, 20 for the virus scanner, and 1 to 10 for the
screening program, besides the wait for a place at the last two. Past a minute in all, the instance answers `451` and the other
server sends the message again.

The instance checks the [records](mail.md#the-records-of-a-domain) of each domain
with inboxes once a day, one domain after the other. With **This server** it
needs port 25 and port 443 towards other servers: over 443 it fetches the
[TLS policies](mail.md#deliver-from-this-server) of the domains it writes to.

## Limits

They are fixed, except where a setting is named.

| | |
| --- | --- |
| Message received | 25 MB (`INBOX_MAX_MESSAGE_MB`), 1,000 header fields |
| Message sent | 50 recipients, 500 KB of text, 1 MB of HTML, 10 MB of attachments |
| Sent by an inbox | 100 in 24 hours, until a person changes it |
| Sent without a person | 10 in a conversation in an hour, 50 to an address in 24 hours, and [others](mail.md#how-fast-mail-leaves) |
| Sent to Gmail by a domain | no limit; **Sending** warns from [4,000 in 24 hours](mail.md#mail-to-gmail) |
| Messages of an agent or a key that wait | 50, each for 14 days (`INBOX_APPROVAL_DAYS`) |
| Sites that links of an inbox may go to | 100 |
| SMTP connections | 200, and 10 from one address |
| Messages on an SMTP connection | 100, with 100 recipients each |
| Messages from one network over SMTP | 60 a minute and 5,000 a day; a network is an IPv4 address or a /64 of IPv6 |
| Messages an inbox receives over SMTP | 10,000 a day |
| Messages read at once | 4; others wait on disk |
| Requests with more than 1 MB of JSON at once | 2; others wait |
| Block lists | 5, with 3 seconds for each answer |
| Messages at the virus scanner at once | 4, with 20 seconds each; others wait |
| Questions to the screening program at once | 8, with 1 to 10 seconds each; others wait. After 5 in a row without an answer, one a minute |
| Note of the screening program | 200 characters |
| Events in one `POST /v1/returns` | 500 |
| Messages sent to the relay at once | 4 |
| Tries of a notice | 8 in 24 hours, apart from other mail |
| Text file that is masked for an agent | 5 MB |
| Attached page or calendar that an agent reads as text | 2 MB, of which 200 KB of text |
| Webhook events at once | 32, and 4 to one endpoint |
| Passwords tried | 5 in a row, then one every 12 seconds, from one address |
| Passkeys of a person | 20 |
| OAuth clients nobody allowed | 1,000, each for a day |
| Log of webhook events | 7 days |
| Events that wait for a webhook that is off | 7 days |
| Session of a person | 14 days |
| Link to join | 7 days, once |
| Link to choose a password | 24 hours, once |

Past the two limits of messages over SMTP the instance answers `452`, and the
other server tries again later. They are kept in memory: a minute and a day
start with the first message, and a restart starts them anew. They do not hold
for `/v1/ingest`, for a private address, which is most often a proxy in front
of many senders, and for the machine itself when the hostname is `localhost`.

## Stop

On `SIGTERM` the instance takes no new connections, answers the waits that
are open with `timed_out` and their cursor, and gives a message that is on
its way to the relay 10 seconds. It ends within 30 seconds, which is the time
`compose.yaml` and the systemd unit give it.

When the disk is full, SMTP answers `451` and senders try again, and the
result of a sent message or event is stored as soon as there is room.

## Logs and health

The log goes to standard error. It says when a [block
list](mail.md#block-lists) is not used, when the virus scanner did not look at a
message, and when the screening program gave no answer that counts.

`/healthz` answers `ok` while the database answers, without a password, also on
port 80.

The container checks it every 30 seconds.

## Metrics

`/metrics` has the queue, the deliveries and the failures of the instance, in
the format of Prometheus. It is off until `INBOX_METRICS_KEY` has a value, such
as the output of `openssl rand -hex 32`. That key reads the metrics and opens
nothing else; no other key and no person reads them. They are numbers alone,
without an address, a name or a subject.

```yaml
scrape_configs:
  - job_name: inbox
    scheme: https
    authorization:
      credentials_file: /etc/prometheus/inbox-metrics-key
    static_configs:
      - targets: [inbox.example.com]
```

| What waits now | |
| --- | --- |
| `inbox_messages{status}` | messages that are `queued`, `sending`, `waiting_approval` or `held` |
| `inbox_oldest_message_seconds{status}` | age of the oldest one that is `waiting_approval` or `held` |
| `inbox_queue_delay_seconds` | how long the next message to send has been due |
| `inbox_webhook_events` | events that wait for a webhook |
| `inbox_webhooks_stopped` | webhooks that are off after an event failed for 34 hours |
| `inbox_database_bytes` | size of the database, without the messages on disk |

| What happened since the start | |
| --- | --- |
| `inbox_received_messages_total{status}` | messages that arrived in an inbox, `received` or `held` |
| `inbox_smtp_refusals_total{code}` | answers of the SMTP server that took nothing: 550 for no such inbox, 552 for too large, 554 for a message it cannot read or with a bare CR or LF, 452 past a [limit](#limits), 421 for too much on one connection, 451 for a failure of the instance |
| `inbox_returned_messages_total` | sent messages that came back |
| `inbox_delivery_attempts_total{result}` | tries to send a message: `sent`, `retry` or `failed` |
| `inbox_delivery_attempt_seconds` | how long each took, as a histogram |
| `inbox_webhook_attempts_total{result}` | tries to send an event |
| `inbox_notice_attempts_total{result}` | tries to tell a person that mail waits |
| `inbox_http_requests_total{code}` | answers over HTTP |
| `inbox_log_errors_total` | errors in the log |

These counters start at 0 when the instance starts, which `rate()` and
`increase()` allow for. `inbox_build_info` has the version, and
`process_start_time_seconds` when it started.

Alerts to start with:

```yaml
groups:
  - name: inbox
    rules:
      - alert: InboxDown
        expr: up{job="inbox"} == 0
        for: 5m
      - alert: InboxMailDoesNotLeave
        expr: inbox_queue_delay_seconds > 300
        for: 5m
      - alert: InboxDeliveriesFail
        expr: increase(inbox_delivery_attempts_total{result=~"retry|failed"}[1h]) > 10
      - alert: InboxCannotReceive
        expr: increase(inbox_smtp_refusals_total{code="451"}[15m]) > 0
      - alert: InboxWebhookStopped
        expr: inbox_webhooks_stopped > 0
      - alert: InboxNobodyApproves
        expr: inbox_oldest_message_seconds{status="waiting_approval"} > 86400
      - alert: InboxErrors
        expr: increase(inbox_log_errors_total[15m]) > 0
        for: 15m
```
