data "aws_ec2_instance_type" "server" {
  instance_type = var.instance_type
}

data "aws_ec2_instance_type_offerings" "server" {
  location_type = "availability-zone"

  filter {
    name   = "instance-type"
    values = [var.instance_type]
  }
}

data "aws_ssm_parameter" "ubuntu" {
  name = "/aws/service/canonical/ubuntu/server/26.04/stable/current/${local.arch}/hvm/ebs-gp3/ami-id"
}

locals {
  arch = contains(data.aws_ec2_instance_type.server.supported_architectures, "arm64") ? "arm64" : "amd64"
  zone = sort(data.aws_ec2_instance_type_offerings.server.locations)[0]
}

module "server" {
  source = "../server"

  hostname      = var.hostname
  address       = aws_eip.server.public_ip
  relay_url     = var.ses ? local.ses_relay_url : var.relay_url
  settings      = var.settings
  inbox_version = var.inbox_version
  disks         = ["/dev/disk/by-id/nvme-Amazon_Elastic_Block_Store_${replace(aws_ebs_volume.mail.id, "-", "")}", "/dev/xvdf"]
  records       = local.ses_records
}

resource "aws_vpc" "inbox" {
  cidr_block = "10.25.0.0/24"
}

resource "aws_subnet" "inbox" {
  vpc_id            = aws_vpc.inbox.id
  cidr_block        = aws_vpc.inbox.cidr_block
  availability_zone = local.zone
}

resource "aws_internet_gateway" "inbox" {
  vpc_id = aws_vpc.inbox.id
}

resource "aws_default_route_table" "inbox" {
  default_route_table_id = aws_vpc.inbox.default_route_table_id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.inbox.id
  }
}

resource "aws_security_group" "inbox" {
  name        = "inbox"
  description = "Mail, and the console over HTTPS"
  vpc_id      = aws_vpc.inbox.id
}

resource "aws_vpc_security_group_ingress_rule" "public" {
  for_each = toset(["25", "80", "443"])

  security_group_id = aws_security_group.inbox.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = each.value
  to_port           = each.value
}

resource "aws_vpc_security_group_ingress_rule" "ssh" {
  for_each = toset(var.ssh_from)

  security_group_id = aws_security_group.inbox.id
  cidr_ipv4         = each.value
  ip_protocol       = "tcp"
  from_port         = 22
  to_port           = 22
}

resource "aws_vpc_security_group_egress_rule" "all" {
  security_group_id = aws_security_group.inbox.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

resource "aws_iam_role" "server" {
  name_prefix = "inbox-server-"
  assume_role_policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "ec2.amazonaws.com" } }]
  })
}

resource "aws_iam_role_policy_attachment" "session_manager" {
  role       = aws_iam_role.server.name
  policy_arn = "arn:${data.aws_partition.current.partition}:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

data "aws_partition" "current" {}

resource "aws_iam_instance_profile" "server" {
  name_prefix = "inbox-server-"
  role        = aws_iam_role.server.name
}

resource "aws_eip" "server" {
  domain = "vpc"
}

resource "aws_eip_association" "server" {
  allocation_id = aws_eip.server.id
  instance_id   = aws_instance.server.id
}

resource "aws_ebs_volume" "mail" {
  availability_zone = local.zone
  size              = var.disk_gb
  type              = "gp3"
  encrypted         = true
  final_snapshot    = true
}

resource "aws_volume_attachment" "mail" {
  device_name                    = "/dev/sdf"
  volume_id                      = aws_ebs_volume.mail.id
  instance_id                    = aws_instance.server.id
  stop_instance_before_detaching = true
}

resource "aws_instance" "server" {
  ami                         = data.aws_ssm_parameter.ubuntu.insecure_value
  instance_type               = var.instance_type
  subnet_id                   = aws_subnet.inbox.id
  vpc_security_group_ids      = [aws_security_group.inbox.id]
  iam_instance_profile        = aws_iam_instance_profile.server.name
  associate_public_ip_address = true
  user_data                   = module.server.user_data
  user_data_replace_on_change = true

  metadata_options {
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  root_block_device {
    volume_size = 10
    volume_type = "gp3"
    encrypted   = true
  }

  lifecycle {
    ignore_changes = [ami]
  }

  depends_on = [aws_default_route_table.inbox]
}

resource "aws_route53_record" "inbox" {
  for_each = var.route53_zone_id == "" ? {} : { for i, r in module.server.records : "${r.type}-${i}" => r }

  zone_id = var.route53_zone_id
  name    = each.value.name
  type    = each.value.type
  ttl     = 300
  records = [each.value.value]
}
