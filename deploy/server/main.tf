resource "random_password" "setup_code" {
  length  = 32
  special = false
}

locals {
  settings = merge(var.settings, {
    INBOX_HOSTNAME   = var.hostname
    INBOX_SETUP_CODE = random_password.setup_code.result
  }, var.relay_url == "" ? {} : { INBOX_RELAY_URL = var.relay_url })

  records = concat(
    [
      { name = var.hostname, type = "A", value = var.address },
      { name = var.hostname, type = "MX", value = "10 ${var.hostname}" },
      { name = "_dmarc.${var.hostname}", type = "TXT", value = "v=DMARC1; p=quarantine" },
    ],
    nonsensitive(var.relay_url == "direct") ? [
      { name = var.hostname, type = "TXT", value = "v=spf1 a:${var.hostname} -all" },
    ] : [],
    var.records,
  )
}
