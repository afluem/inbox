variable "subscription_id" {
  description = "The id of the Azure subscription"
  type        = string
}

variable "location" {
  description = "The region, such as westeurope"
  type        = string
}

variable "ssh_public_key" {
  description = "The key of the user inbox-admin, such as the content of ~/.ssh/id_ed25519.pub. Azure asks for one even when ssh_from is empty"
  type        = string
}

variable "hostname" {
  description = "The name of the server, such as inbox.example.com. Mail arrives at anything@ this name"
  type        = string
}

variable "relay_url" {
  description = "How mail leaves: smtp://user:password@host:587, smtps://user:password@host:465, direct, or empty to choose in the console"
  type        = string
  default     = ""
  sensitive   = true
}

variable "settings" {
  description = "More settings of docs/configuration.md, such as { INBOX_RETENTION_DAYS = \"90\" }"
  type        = map(string)
  default     = {}
}

variable "inbox_version" {
  description = "The release to install, such as 0.2.0; empty is the one of this copy of the repository"
  type        = string
  default     = ""
}

variable "disk_gb" {
  description = "The size of the disk with the mail"
  type        = number
  default     = 20
}

variable "ssh_from" {
  description = "Networks that may use SSH, such as 203.0.113.0/24"
  type        = list(string)
  default     = []
}

variable "dns_zone" {
  description = "The Azure DNS zone that gets the DNS records, and its resource group; null to create them yourself"
  type        = object({ name = string, resource_group = string })
  default     = null
}

variable "vm_size" {
  description = "The size of the server"
  type        = string
  default     = "Standard_B2ats_v2"
}
