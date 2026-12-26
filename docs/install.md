# Install

One process serves one data directory. Do not start two on the same one.

| You have | Use |
| --- | --- |
| an account at AWS, Google Cloud or Azure | [deploy](../deploy/README.md), which makes the server and what surrounds it |
| a domain at Cloudflare and a machine without a public address | [deploy/cloudflare](../deploy/README.md#cloudflare) |
| a Linux server | [the installer](#linux-server) |
| Docker or Kubernetes | [the container](#container) |

## What the server needs

- 1 vCPU and 512 MB of memory are enough to start: see
  [size](operations.md#size) for measurements.
- A name that points at it, such as `inbox.example.com` (A, and AAAA if it
  has IPv6).
- Ports 25 (mail), 80 and 443 (console, API, certificate) open to the
  internet. Many providers block port 25: see
  [no port 25](#no-port-25).

Setting `INBOX_HOSTNAME` turns on TLS and accepts the
[Let's Encrypt terms](https://letsencrypt.org/repository/). While the name
does not point at the server, the log says so and the instance asks again
after 2, 10 and then every 15 minutes.

## Container

[compose.yaml](../compose.yaml) runs the image without root, without
capabilities and with a read-only file system.

```
export INBOX_HOSTNAME=inbox.example.com
docker compose up -d
docker compose logs inbox
```

Put the variable in a `.env` file next to it to keep it.
The data is in the `data` volume.

To build the image instead of downloading it:

```
docker compose up -d --build
```

On Kubernetes, use one replica with a persistent volume, the `Recreate`
strategy, and the sysctl `net.ipv4.ip_unprivileged_port_start=0` (or other
ports, with [settings](configuration.md)).

## Linux server

```
git clone https://github.com/afluem/inbox && cd inbox/deploy
sudo INBOX_HOSTNAME=inbox.example.com ./install.sh
```

[install.sh](../deploy/install.sh) needs systemd. It downloads the release,
checks it against its checksum and runs it as the user `inbox`, which can bind
ports below 1024 and write only to `/var/lib/inbox`. Every `INBOX_` variable in
its environment is stored in `/etc/inbox/inbox.env`, which only root reads. It
stops before it changes the service when another program uses port 25, 80 or
443, and names it. It ends when the instance answers, and waits up to 3 minutes
for that.

| To | Do |
| --- | --- |
| read the log | `sudo journalctl -u inbox` |
| change a setting | `sudo INBOX_RETENTION_DAYS=90 ./install.sh`, or edit `/etc/inbox/inbox.env` and `sudo systemctl restart inbox` |
| upgrade | `git pull && sudo ./install.sh` |
| install without internet | `sudo ./install.sh --archive inbox_0.1.0_linux_amd64.tar.gz` |

## Binary

Each [release](https://github.com/afluem/inbox/releases) has archives for
Linux and macOS with a `checksums.txt` and a build attestation:

```
sha256sum --check --ignore-missing checksums.txt
gh attestation verify inbox_*_linux_amd64.tar.gz --repo afluem/inbox
```

To look at it on a Mac with Apple silicon, with [sample mail](../samples/README.md):

<!-- x-release-please-start-version -->
```
version=0.12.1
curl -fsSL "https://github.com/afluem/inbox/releases/download/v$version/inbox_${version}_darwin_arm64.tar.gz" | tar -xz inbox inbox-scenarios
./inbox demo
```
<!-- x-release-please-end -->

The other archives end in `darwin_amd64`, `linux_amd64` and `linux_arm64`. macOS
blocks a program that a browser downloaded, not one from `curl`.

## Behind a proxy

When something else already serves 443, let it terminate TLS:

```
INBOX_HOSTNAME=inbox.example.com
INBOX_TLS=off
INBOX_HTTP_ADDR=127.0.0.1:8080
INBOX_TRUSTED_PROXIES=127.0.0.1
```

The proxy must pass the `Host` header, allow requests of 25 MB (or
`INBOX_MAX_MESSAGE_MB`) and wait six minutes for an answer, since an agent may
wait five for a message. Cloudflare ends a request after about two minutes, so
behind it a wait ends after 100 seconds and the agent calls again. With
Caddy, `reverse_proxy 127.0.0.1:8080` is enough. Port 25 still comes
straight to the instance, which shows senders a certificate it signed
itself; they encrypt to it.

## No port 25

Anything that receives mail can hand it in over HTTP. Create an API key with
**Hand in mail** access, which can do nothing else, or choose one with
`INBOX_INGEST_KEY`, and post the raw message:

```
curl -s -H "Authorization: Bearer $INBOX_INGEST_KEY" -H 'Content-Type: message/rfc822' \
  -H 'Envelope-To: signup@inbox.example.com' -H 'Envelope-From: no-reply@example.org' \
  -H 'Client-IP: 192.0.2.10' -H 'Client-Helo: mail.example.org' \
  --data-binary @message.eml https://inbox.example.com/v1/ingest
```

Send `Client-IP` when you know it. Without it SPF cannot be checked, and a
message that only passes SPF, from a domain that asks receivers to refuse
forged mail, is held for a person.

[worker.js](../deploy/cloudflare/worker.js) does this from a Cloudflare Email
Worker, and [deploy/cloudflare](../deploy/README.md#cloudflare) sets it up.
