variable "region" {
  description = "The AWS region, such as eu-west-1"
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

variable "ses" {
  description = "Send with Amazon SES: verifies the name and creates the SMTP credential"
  type        = bool
  default     = false
}

variable "route53_zone_id" {
  description = "The Route 53 zone that gets the DNS records; empty to create them yourself"
  type        = string
  default     = ""
}

variable "instance_type" {
  description = "The size of the server"
  type        = string
  default     = "t4g.micro"
}
