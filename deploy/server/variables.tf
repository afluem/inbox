variable "hostname" {
  description = "The name of the server, such as inbox.example.com"
  type        = string

  validation {
    condition     = can(regex("^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z][a-z0-9-]*[a-z0-9]$", var.hostname))
    error_message = "Use a full name in lowercase, such as inbox.example.com."
  }
}

variable "address" {
  description = "The public IPv4 address of the server"
  type        = string
}

variable "relay_url" {
  description = "How mail leaves: smtp://user:password@host:587, smtps://user:password@host:465, direct, or empty to choose in the console"
  type        = string
  sensitive   = true
}

variable "settings" {
  description = "More INBOX_ settings"
  type        = map(string)
}

variable "inbox_version" {
  description = "The release to install; empty is the one of deploy/install.sh"
  type        = string
}

variable "disks" {
  description = "The paths the data disk may have on the server"
  type        = list(string)
}

variable "records" {
  description = "More DNS records"
  type        = list(object({ name = string, type = string, value = string }))
  default     = []
}
