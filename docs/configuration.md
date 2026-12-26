# Configuration

Settings are environment variables, and all are optional. Each also works
with `_FILE` at the end of its name, as the path of a file with the value. A
name that starts with `INBOX_` and is not here stops the start, so a typo
shows.

| Setting | Default | Meaning |
| --- | --- | --- |
| `INBOX_HOSTNAME` | `localhost` | The name of the server. It turns on TLS and the standard ports |
| `INBOX_RELAY_URL` | chosen in the console | How mail leaves: `smtp://user:password@host:587` (STARTTLS), `smtps://user:password@host:465`, or `direct` to [deliver it from this server](mail.md#deliver-from-this-server). `?tls=off` is for a server on a private network without a password. Once set, the console shows it and cannot change it |
| `INBOX_DATA_DIR` | `data` | Where everything is stored |
| `INBOX_PUBLIC_URL` | `https://<hostname>` | The address people and agents use, when it is another one. [Passkeys](people.md#passkeys) belong to its host |
| `INBOX_TLS` | `auto` with a hostname | `off` when a proxy terminates TLS |
| `INBOX_HTTP_ADDR` | `:8080` | Where the console and the API listen without TLS. With TLS they use 443 and 80 |
| `INBOX_SMTP_ADDR` | `:25`, or `:2525` without a hostname | Where mail arrives |
| `INBOX_DNS_SERVER` | the one of the system | The DNS server it asks about senders and recipients, as `10.0.0.2` or `10.0.0.2:5353` |
| `INBOX_DNSBL` | none | The zones of up to 5 [block lists](mail.md#block-lists), separated by commas, that it asks about each server that connects to the SMTP port |
| `INBOX_CLAMD` | none | Where a [virus scanner](mail.md#virus-scanner) listens, as `/run/clamav/clamd.sock` or `127.0.0.1:3310`: a socket, or a host with a private address |
| `INBOX_TRUSTED_PROXIES` | none | Addresses or networks, separated by commas, whose `X-Forwarded-For` counts |
| `INBOX_DEFAULT_SEND_POLICY` | `approval` | What a new inbox may [send alone](mail.md#sending): `approval`, `replies` or `anyone` |
| `INBOX_DAILY_FIRST_CONTACTS` | `100` | How many people [nobody here had mail with](mail.md#how-fast-mail-leaves) agents and keys write to in 24 hours without a person, for the whole instance |
| `INBOX_APPROVAL_DAYS` | `14` | How long a message waits for a person before the instance rejects it; 0 waits forever |
| `INBOX_RETENTION_DAYS` | `0` | Deletes messages older than this; 0 keeps them |
| `INBOX_MAX_MESSAGE_MB` | `25` | The largest message it receives, 1 to 100 |
| `INBOX_WEBHOOK_PRIVATE_NETWORKS` | `false` | Lets webhooks and the [screening program](api.md#screening-program) use private addresses and http |
| `INBOX_SETUP_CODE` | random, in the log | The code that creates the first account, at least 16 characters; the others are [invited](people.md) |
| `INBOX_METRICS_KEY` | none | Turns on the [metrics](operations.md#metrics) and reads them, and nothing else; at least 32 characters |
| `INBOX_INGEST_KEY` | none | A key that can only [hand mail in](install.md#no-port-25), at least 32 characters |
| `INBOX_SECRET_KEY` | `secret.key` in the data directory | The key that webhook secrets come from and that encrypts the sending password, at least 32 characters |

## Commands

| Command | Does |
| --- | --- |
| `inbox` or `inbox serve` | runs the instance. What it says at the start, the address and the link that creates the first account, goes to standard error with the [log](operations.md#logs-and-health) |
| `inbox demo [USE CASE ...]` | runs an instance full of [sample mail](../samples/README.md) and removes it at the end. `inbox help` lists the use cases. It reads `INBOX_HTTP_ADDR` and `INBOX_PUBLIC_URL` and no other setting. Without the first only this machine reaches it; where others do, its password is random |
| `inbox reset-password EMAIL` | sets a new password, read from standard input, removes the passkeys and logs the person out everywhere |
| `inbox backup FILE` | writes a [backup](operations.md#backup) while the instance runs |
| `inbox healthcheck` | asks the running instance whether it answers; exit code 0 or 1 |
| `inbox openapi` | prints the OpenAPI document |
| `inbox version` | prints the version, as `--version` and `-v` do |
| `inbox help` | lists the commands, the use cases of the demo and the settings, as `--help` and `-h` do after any command |

In a container: `docker compose exec inbox inbox reset-password ana@example.com`.
