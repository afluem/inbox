output "env" {
  description = "The .env file of compose.yaml"
  sensitive   = true
  value       = <<-EOT
    INBOX_HOSTNAME=${var.domain}
    INBOX_PUBLIC_URL=https://${local.hostname}
    INBOX_SETUP_CODE=${random_password.setup_code.result}
    INBOX_INGEST_KEY=${random_password.ingest_key.result}
    TUNNEL_TOKEN=${data.cloudflare_zero_trust_tunnel_cloudflared_token.inbox.token}
  EOT
}

output "setup_url" {
  description = "Creates the first account, once the containers run"
  sensitive   = true
  value       = "https://${local.hostname}/setup#${random_password.setup_code.result}"
}

output "mcp_url" {
  description = "What agents connect to"
  value       = "https://${local.hostname}/mcp"
}
