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

output "address" {
  description = "The address of the server, for ssh inbox-admin@ when ssh_from allows it"
  value       = azurerm_public_ip.server.ip_address
}
