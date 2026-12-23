output "user_data" {
  description = "The script of the first boot"
  sensitive   = true
  value = templatefile("${path.module}/first-boot.sh.tftpl", {
    disks    = var.disks
    install  = file("${path.module}/../install.sh")
    settings = local.settings
    version  = var.inbox_version
  })
}

output "records" {
  description = "The DNS records of the instance"
  value       = local.records
}

output "setup_url" {
  description = "Creates the first account"
  sensitive   = true
  value       = "https://${var.hostname}/setup#${random_password.setup_code.result}"
}
