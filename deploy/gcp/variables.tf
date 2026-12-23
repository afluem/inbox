variable "project" {
  description = "The id of the Google Cloud project"
  type        = string
}

variable "region" {
  description = "The region, such as europe-west1"
  type        = string
}

variable "zone" {
  description = "A zone of the region, such as europe-west1-b"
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
  description = "The name of the Cloud DNS managed zone that gets the DNS records; empty to create them yourself"
  type        = string
  default     = ""
}

variable "machine_type" {
  description = "The size of the server"
  type        = string
  default     = "e2-micro"
}
