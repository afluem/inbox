variable "account_id" {
  description = "The id of the Cloudflare account"
  type        = string
}

variable "zone_id" {
  description = "The id of the zone of the domain"
  type        = string
}

variable "domain" {
  description = "The domain of the zone, such as example.com. All its mail goes to inbox, so use one without other mailboxes"
  type        = string
}

variable "console" {
  description = "The name of the console and the API in that domain"
  type        = string
  default     = "inbox"
}

variable "service" {
  description = "Where cloudflared reaches inbox: http://inbox:8080 with compose.yaml, http://localhost:8080 on the same server"
  type        = string
  default     = "http://inbox:8080"
}
