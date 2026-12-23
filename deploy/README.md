# Deploy

Each folder makes everything an instance needs in one cloud, from an empty
account: network, firewall, server, a disk for the mail that outlives the
server, and a fixed address. The server runs the same program everywhere.

| Where | Folder | Mail arrives | DNS records it can write |
| --- | --- | --- | --- |
| Any Linux server | [install.sh](install.sh) | on port 25 | none |
| AWS | [aws](aws) | on port 25 | Route 53 |
| Google Cloud | [gcp](gcp) | on port 25 | Cloud DNS |
| Azure | [azure](azure) | on port 25 | Azure DNS |
| Cloudflare, with a machine of yours | [cloudflare](cloudflare) | through Email Routing | Cloudflare DNS |

Requirements for the clouds: [OpenTofu](https://opentofu.org/) or Terraform,
1.9 or later, and the command-line tool of the cloud, signed in. The commands
below use `tofu`; `terraform` takes the same ones.

The state file holds the setup code and any sending password. Keep it in an
encrypted backend that only you read.

## Any Linux server

It needs systemd, and ports 25, 80 and 443 open to the internet.

```
git clone https://github.com/afluem/inbox && cd inbox/deploy
sudo INBOX_HOSTNAME=inbox.example.com ./install.sh
```

It checks the download against its checksum, runs the program as a service
without root, and prints the link that creates your account. Settings are in
`/etc/inbox/inbox.env` and mail in `/var/lib/inbox`. A newer copy of the script
upgrades the server and keeps both.

## AWS

```
cd aws
tofu init
tofu apply -var region=eu-west-1 -var hostname=inbox.example.com -var ses=true
```

`ses=true` verifies the name in Amazon SES and gives the server an SMTP
credential that sends only as that name. A new SES account writes only to
verified addresses until AWS grants
[production access](https://docs.aws.amazon.com/ses/latest/dg/request-production-access.html).
Leave it out to choose another service in the console.

`-var route53_zone_id=Z...` writes the DNS records. Session Manager opens a
shell: `tofu output shell`.

## Google Cloud

```
cd gcp
tofu init
tofu apply -var project=my-project -var region=europe-west1 -var zone=europe-west1-b \
  -var hostname=inbox.example.com
```

`-var dns_zone=example-com` writes the DNS records, by the name of the managed
zone. Google Cloud has no sending service of its own: choose one in the
console.

## Azure

```
cd azure
tofu init
tofu apply -var subscription_id=... -var location=westeurope \
  -var hostname=inbox.example.com -var ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
```

`-var 'dns_zone={name="example.com",resource_group="dns"}'` writes the DNS
records. Azure retires Communication Services Email on 2028-09-30, so choose
another sending service in the console.

## Cloudflare

Cloudflare receives the mail and serves the console through a tunnel, so the
machine that runs the program needs no public address and no open port: a
server in any cloud, or one at home. It does need a disk that lasts, which
Cloudflare Containers do not have.

All mail of the domain goes to the instance, since Cloudflare has a rule for
every address only at the top of a zone. Use a domain without other
mailboxes.

```
cd cloudflare
export CLOUDFLARE_API_TOKEN=...
tofu init
tofu apply -var account_id=... -var zone_id=... -var domain=example.com
tofu output -raw env > .env
docker compose up -d --build
```

The token needs, on the account, Workers Scripts and Cloudflare Tunnel, and on
the zone, DNS, Zone Settings and Email Routing Rules, all with Edit.

The console is at `https://inbox.example.com`, and mail arrives at
`anything@example.com`. Without Docker, run [install.sh](install.sh) with the
settings of `.env` and those of [compose.yaml](cloudflare/compose.yaml), apply with
`-var service=http://localhost:8080`, and start `cloudflared` with the token.

A Worker does not know the address of the server that sent a message, so SPF
cannot be checked. [No port 25](../docs/install.md#no-port-25) says what that
changes.

## After the first apply

1. Create the DNS records that `tofu output dns_records` lists, unless a zone
   variable wrote them.
2. Open `tofu output -raw setup_url` and create your account. The certificate
   comes once the name leads to the server.
3. In the console, **Sending** connects a service and sends a test that comes
   back, and **Domains** checks the DNS records.

## Sending

AWS, Google Cloud and Azure block port 25 towards other servers by default,
so mail leaves through a service on port 587 or 465. There are two ways to
choose it:

- in the console, under **Sending**, which stores the password encrypted;
- with `-var relay_url=smtp://user:password@host:587`, which the console then
  shows and cannot change. `direct` delivers without a service, where the
  provider opened port 25.

[Mail](../docs/mail.md#send) has the services and what each needs.

## Change, upgrade, remove

- `-var 'settings={INBOX_RETENTION_DAYS="90"}'` sets any
  [setting](../docs/configuration.md).
- A newer copy of this repository, or `-var inbox_version=`, upgrades. A change
  of version or settings makes a new server with the same disk and address,
  and the instance is away for a few minutes. Senders try again.
- `-var 'ssh_from=["203.0.113.0/24"]'` opens SSH; it is closed otherwise.
- `tofu destroy` on AWS and Google Cloud leaves a snapshot of the disk. On
  Azure it stops before the disk: take a [backup](../docs/operations.md#backup),
  then remove `prevent_destroy` in `azure/main.tf`.
