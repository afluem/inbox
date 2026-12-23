mock_provider "cloudflare" {
  mock_resource "cloudflare_zero_trust_tunnel_cloudflared" {
    defaults = { id = "f70ff985-a4ef-4643-bbbc-4a0ed4fc8415" }
  }

  mock_data "cloudflare_zero_trust_tunnel_cloudflared_token" {
    defaults = { token = "tunnel-token" }
  }
}

variables {
  account_id = "023e105f4ecef8ad9ca31a8372d0c353"
  zone_id    = "023e105f4ecef8ad9ca31a8372d0c353"
  domain     = "example.com"
}

run "mail_and_console" {
  assert {
    condition     = strcontains(output.env, "INBOX_HOSTNAME=example.com\n") && strcontains(output.env, "INBOX_PUBLIC_URL=https://inbox.example.com\n") && strcontains(output.env, "TUNNEL_TOKEN=tunnel-token\n")
    error_message = "the containers get other names than the ones Cloudflare serves"
  }

  assert {
    condition     = one([for b in cloudflare_workers_script.mail.bindings : b.text if b.name == "INBOX_INGEST_KEY"]) == random_password.ingest_key.result && strcontains(output.env, "INBOX_INGEST_KEY=${random_password.ingest_key.result}\n")
    error_message = "the Worker and the instance have different keys"
  }

  assert {
    condition     = cloudflare_email_routing_catch_all.mail.actions[0].value == tolist([cloudflare_workers_script.mail.script_name])
    error_message = "mail does not reach the Worker"
  }
}
