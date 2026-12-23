mock_provider "aws" {
  mock_data "aws_ec2_instance_type_offerings" {
    defaults = { locations = ["eu-west-1b", "eu-west-1a"] }
  }

  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }

  mock_data "aws_ec2_instance_type" {
    defaults = { supported_architectures = ["arm64"] }
  }

  mock_resource "aws_ses_domain_dkim" {
    defaults = { dkim_tokens = ["one", "two", "three"] }
  }

  mock_resource "aws_iam_access_key" {
    defaults = { id = "AKIAEXAMPLE", ses_smtp_password_v4 = "a+b/c=" }
  }

  mock_resource "aws_iam_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/inbox" }
  }

  mock_resource "aws_eip" {
    defaults = { public_ip = "192.0.2.10" }
  }

  mock_resource "aws_ebs_volume" {
    defaults = { id = "vol-0123456789abcdef0" }
  }
}

mock_provider "random" {}

variables {
  region   = "eu-west-1"
  hostname = "inbox.example.com"
}

run "server" {
  assert {
    condition     = data.aws_ssm_parameter.ubuntu.name == "/aws/service/canonical/ubuntu/server/26.04/stable/current/arm64/hvm/ebs-gp3/ami-id"
    error_message = "the image has another architecture than the server"
  }

  assert {
    condition     = aws_subnet.inbox.availability_zone == aws_ebs_volume.mail.availability_zone
    error_message = "the disk is in another zone than the server"
  }

  assert {
    condition     = strcontains(aws_instance.server.user_data, "nvme-Amazon_Elastic_Block_Store_vol0123456789abcdef0")
    error_message = "the server does not look for its disk"
  }

  assert {
    condition     = length(aws_instance.server.user_data) < 16384
    error_message = "EC2 takes at most 16 KB of user data"
  }

  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.public) == 3 && length(aws_vpc_security_group_ingress_rule.ssh) == 0
    error_message = "the open ports are not 25, 80 and 443"
  }

  assert {
    condition     = length(aws_route53_record.inbox) == 0 && length(aws_iam_user.smtp) == 0
    error_message = "it makes records or credentials nobody asked for"
  }
}

run "sends_with_ses" {
  variables {
    ses             = true
    route53_zone_id = "Z0123456789"
  }

  assert {
    condition     = strcontains(aws_instance.server.user_data, "export INBOX_RELAY_URL='smtp://AKIAEXAMPLE:a%2Bb%2Fc%3D@email-smtp.eu-west-1.amazonaws.com:587'")
    error_message = "the server does not send with the credential"
  }

  assert {
    condition     = length([for r in aws_route53_record.inbox : r if r.type == "CNAME" && endswith(one(r.records), ".dkim.amazonses.com")]) == 3
    error_message = "the DKIM records are missing"
  }
}
