// The server re-packer runs on (web UI + jobs): one Debian machine in the
// storage bucket's region. Ansible in the re-packer repo (deploy/ansible)
// installs everything on it. Only SSH is open; the UI is reached through an
// SSH tunnel. The instance role reads the storage bucket (policy in
// re-packer-access.tf), so no AWS keys are stored on the server.
//
// var.re_packer_server = null (default) creates nothing.

locals {
  re_packer_server_count = var.re_packer_server != null ? 1 : 0
}

// Public subnet of the default VPC: a NAT gateway would charge for every GB
// uploaded to B2.
data "aws_vpc" "default" {
  count   = local.re_packer_server_count
  default = true
}

data "aws_subnets" "re-packer" {
  count = local.re_packer_server_count

  filter {
    name   = "vpc-id"
    values = [data.aws_vpc.default[0].id]
  }
  filter {
    name   = "default-for-az"
    values = ["true"]
  }
}

data "aws_ami" "debian-12-arm64" {
  count       = local.re_packer_server_count
  most_recent = true
  owners      = ["136693071363"] // Debian

  filter {
    name   = "name"
    values = ["debian-12-arm64-*"]
  }
}

resource "aws_iam_role" "re-packer-server" {
  count = local.re_packer_server_count
  name  = "re-packer-server-${var.env}"

  assume_role_policy = jsonencode({
    Version : "2012-10-17",
    Statement : [{
      Effect : "Allow",
      Action : "sts:AssumeRole",
      Principal : { Service : "ec2.amazonaws.com" }
    }]
  })

  tags = {
    Environment = var.env
  }
}

resource "aws_iam_role_policy_attachment" "re-packer-server-storage-read" {
  count      = local.re_packer_server_count
  role       = aws_iam_role.re-packer-server[0].name
  policy_arn = aws_iam_policy.re-packer-storage-read.arn
}

resource "aws_iam_instance_profile" "re-packer-server" {
  count = local.re_packer_server_count
  name  = "re-packer-server-${var.env}"
  role  = aws_iam_role.re-packer-server[0].name
}

resource "aws_key_pair" "re-packer-server" {
  count      = local.re_packer_server_count
  key_name   = "re-packer-server-${var.env}"
  public_key = var.re_packer_server.ssh_public_key
}

resource "aws_security_group" "re-packer-server" {
  count       = local.re_packer_server_count
  name        = "re-packer-server-${var.env}"
  description = "re-packer: SSH from admin addresses only"
  vpc_id      = data.aws_vpc.default[0].id

  ingress {
    description = "SSH"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = var.re_packer_server.admin_cidrs
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = {
    Name        = "re-packer-server-${var.env}"
    Environment = var.env
  }
}

resource "aws_instance" "re-packer-server" {
  count                  = local.re_packer_server_count
  ami                    = data.aws_ami.debian-12-arm64[0].id
  instance_type          = var.re_packer_server.instance_type
  subnet_id              = sort(data.aws_subnets.re-packer[0].ids)[0]
  key_name               = aws_key_pair.re-packer-server[0].key_name
  vpc_security_group_ids = [aws_security_group.re-packer-server[0].id]
  iam_instance_profile   = aws_iam_instance_profile.re-packer-server[0].name

  // Packing keeps an asset's sources and output on disk, per parallel job.
  root_block_device {
    volume_type = "gp3"
    volume_size = var.re_packer_server.disk_gb
    throughput  = 500 // MiB/s; at 250 the disk was the limit while packing
    encrypted   = true
  }

  metadata_options {
    http_endpoint = "enabled"
    http_tokens   = "required"
  }

  tags = {
    Name        = "re-packer-${var.env}"
    Environment = var.env
  }

  lifecycle {
    // A newer Debian image or subnet must not replace the running server.
    ignore_changes = [ami, subnet_id]
  }
}

resource "aws_eip" "re-packer-server" {
  count    = local.re_packer_server_count
  instance = aws_instance.re-packer-server[0].id
  domain   = "vpc"

  tags = {
    Name        = "re-packer-${var.env}"
    Environment = var.env
  }
}

output "re_packer_server_ip" {
  description = "ansible_host for deploy/ansible/inventory.ini in the re-packer repo (user: admin)"
  value       = one(aws_eip.re-packer-server[*].public_ip)
}
