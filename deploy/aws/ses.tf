locals {
  # Regions whose DKIM records have a domain of their own:
  # https://docs.aws.amazon.com/general/latest/gr/ses.html
  ses_own_dkim_domain = [
    "af-south-1", "ap-east-2", "ap-northeast-3", "ap-south-2", "ap-southeast-3", "ap-southeast-4", "ap-southeast-5",
    "ap-southeast-6", "ap-southeast-7", "ca-west-1", "eu-central-2", "eu-south-1", "eu-south-2", "il-central-1",
    "me-central-1", "mx-central-1", "us-gov-east-1",
  ]
  ses_dkim_domain = contains(local.ses_own_dkim_domain, var.region) ? "dkim.${var.region}.amazonses.com" : "dkim.amazonses.com"

  ses_records = var.ses ? [for i in range(3) : {
    name  = "${aws_ses_domain_dkim.inbox[0].dkim_tokens[i]}._domainkey.${var.hostname}"
    type  = "CNAME"
    value = "${aws_ses_domain_dkim.inbox[0].dkim_tokens[i]}.${local.ses_dkim_domain}"
  }] : []

  ses_relay_url = var.ses ? "smtp://${aws_iam_access_key.smtp[0].id}:${urlencode(aws_iam_access_key.smtp[0].ses_smtp_password_v4)}@email-smtp.${var.region}.amazonaws.com:587" : ""
}

resource "aws_ses_domain_identity" "inbox" {
  count = var.ses ? 1 : 0

  domain = var.hostname
}

resource "aws_ses_domain_dkim" "inbox" {
  count = var.ses ? 1 : 0

  domain = aws_ses_domain_identity.inbox[0].domain
}

resource "aws_iam_user" "smtp" {
  count = var.ses ? 1 : 0

  name = "inbox-smtp-${replace(var.hostname, ".", "-")}"
}

resource "aws_iam_user_policy" "smtp" {
  count = var.ses ? 1 : 0

  name = "send"
  user = aws_iam_user.smtp[0].name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "ses:SendRawEmail", Resource = "*", Condition = { StringLike = { "ses:FromAddress" = "*@${var.hostname}" } } }]
  })
}

resource "aws_iam_access_key" "smtp" {
  count = var.ses ? 1 : 0

  user = aws_iam_user.smtp[0].name
}
