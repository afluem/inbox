locals {
  hostname = "${var.console}.${var.domain}"
}

resource "random_password" "setup_code" {
  length  = 32
  special = false
}

resource "random_password" "ingest_key" {
  length  = 48
  special = false
}

resource "cloudflare_zero_trust_tunnel_cloudflared" "inbox" {
  account_id = var.account_id
  name       = "inbox-${replace(var.domain, ".", "-")}"
  config_src = "cloudflare"
}

resource "cloudflare_zero_trust_tunnel_cloudflared_config" "inbox" {
  account_id = var.account_id
  tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.inbox.id
  config = {
    ingress = [
      { hostname = local.hostname, service = var.service },
      { service = "http_status:404" },
    ]
  }
}

data "cloudflare_zero_trust_tunnel_cloudflared_token" "inbox" {
  account_id = var.account_id
  tunnel_id  = cloudflare_zero_trust_tunnel_cloudflared.inbox.id
}

resource "cloudflare_dns_record" "console" {
  zone_id = var.zone_id
  name    = local.hostname
  type    = "CNAME"
  content = "${cloudflare_zero_trust_tunnel_cloudflared.inbox.id}.cfargotunnel.com"
  proxied = true
  ttl     = 1
}

resource "cloudflare_workers_script" "mail" {
  account_id         = var.account_id
  script_name        = "inbox-mail-${replace(var.domain, ".", "-")}"
  content_file       = "${path.module}/worker.js"
  content_sha256     = filesha256("${path.module}/worker.js")
  main_module        = "worker.js"
  compatibility_date = "2026-12-01"
  bindings = [
    { name = "INBOX_URL", type = "plain_text", text = "https://${local.hostname}" },
    { name = "INBOX_INGEST_KEY", type = "secret_text", text = random_password.ingest_key.result },
  ]
  observability = { enabled = true }
}

resource "cloudflare_email_routing_dns" "mail" {
  zone_id = var.zone_id
  name    = var.domain
}

resource "cloudflare_email_routing_catch_all" "mail" {
  zone_id  = var.zone_id
  name     = "inbox"
  enabled  = true
  matchers = [{ type = "all" }]
  actions  = [{ type = "worker", value = [cloudflare_workers_script.mail.script_name] }]

  depends_on = [cloudflare_email_routing_dns.mail]
}
