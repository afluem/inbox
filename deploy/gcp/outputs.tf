output "setup_url" {
  description = "Creates the first account, once the DNS records are there"
  value       = module.server.setup_url
  sensitive   = true
}

output "mcp_url" {
  description = "What agents connect to"
  value       = "https://${var.hostname}/mcp"
}

output "dns_records" {
  description = "The DNS records of the instance"
  value       = module.server.records
}

output "shell" {
  description = "Opens a shell on the server through Identity-Aware Proxy"
  value       = "gcloud compute ssh inbox --project ${var.project} --zone ${var.zone} --tunnel-through-iap"
}
