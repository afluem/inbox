# Install

One process serves one data directory. Do not start two on the same one.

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

Put both variables in a `.env` file next to it to keep them, with
`INBOX_RELAY_URL` when agents should [send mail](mail.md#send-through-a-relay).
The data is in the `data` volume.

To build the image instead of downloading it:

```
docker compose up -d --build
```

On Kubernetes, use one replica with a persistent volume, the `Recreate`
strategy, and the sysctl `net.ipv4.ip_unprivileged_port_start=0` (or other
ports, with [settings](configuration.md)).

## Binary

Each [release](https://github.com/afluem/inbox/releases) has archives for
Linux and macOS with a `checksums.txt` and a build attestation:

```
sha256sum --check --ignore-missing checksums.txt
gh attestation verify inbox_*_linux_amd64.tar.gz --repo afluem/inbox
tar -xzf inbox_*_linux_amd64.tar.gz inbox
sudo install inbox /usr/local/bin/inbox
```

A systemd unit, `/etc/systemd/system/inbox.service`:

```ini
[Unit]
Description=Email inboxes for agents
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=/usr/local/bin/inbox
Environment=INBOX_HOSTNAME=inbox.example.com
Environment=INBOX_DATA_DIR=/var/lib/inbox
DynamicUser=yes
StateDirectory=inbox
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
Restart=on-failure
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target
```

```
sudo systemctl enable --now inbox
sudo journalctl -u inbox
```

For the relay password, use `LoadCredential` and
`INBOX_RELAY_URL_FILE=%d/relay` instead of an `Environment` line.

## Behind a proxy

When something else already serves 443, let it terminate TLS:

```
INBOX_HOSTNAME=inbox.example.com
INBOX_TLS=off
INBOX_HTTP_ADDR=127.0.0.1:8080
INBOX_TRUSTED_PROXIES=127.0.0.1
```

The proxy must pass the `Host` header, allow requests of 25 MB (or `INBOX_MAX_MESSAGE_MB`) and wait six
minutes for an answer, since an agent may wait five for a message. With
Caddy, `reverse_proxy 127.0.0.1:8080` is enough. Port 25 still comes
straight to the instance, which shows senders a certificate it signed
itself; they encrypt to it.

## No port 25

Anything that receives mail can hand it in over HTTP. Create an API key with
**Ingest** access, which can do nothing else, and post the raw message:

```
curl -s -H "Authorization: Bearer $INBOX_INGEST_KEY" -H 'Content-Type: message/rfc822' \
  -H 'Envelope-To: signup@inbox.example.com' -H 'Envelope-From: no-reply@example.org' \
  -H 'Client-IP: 192.0.2.10' -H 'Client-Helo: mail.example.org' \
  --data-binary @message.eml https://inbox.example.com/v1/ingest
```

Send `Client-IP` when you know it. Without it SPF cannot be checked, and a
message that only passes SPF, from a domain that asks receivers to refuse
forged mail, is held for a person.

A Cloudflare Email Worker that does this:

```js
export default {
  async email(message, env) {
    const answer = await fetch(env.INBOX_URL + "/v1/ingest", {
      method: "POST",
      headers: {
        Authorization: "Bearer " + env.INBOX_INGEST_KEY,
        "Content-Type": "message/rfc822",
        "Envelope-From": message.from,
        "Envelope-To": message.to,
      },
      body: await new Response(message.raw).arrayBuffer(),
    });
    if (!answer.ok) throw new Error("inbox answered " + answer.status);
  },
};
```
