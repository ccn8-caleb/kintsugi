# Comment mentioning env, owner and managed-by must not count as tags.
locals {
  owner_tags = { owner = "net-team" }
  all_tags   = merge(local.owner_tags, { team = "net" })
}

resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
  tags       = { Name = "main" } # owner missing (env, managed-by come from default_tags)
}

resource "aws_subnet" "a" {
  vpc_id = aws_vpc.main.id
  tags   = merge(local.all_tags, { Name = "a" })
}

resource "aws_s3_bucket" "logs" {
  bucket = "logs"
  tags   = var.tags
}

resource "aws_iam_role_policy_attachment" "x" {
  role       = "r"
  policy_arn = "arn"
}

resource "google_storage_bucket" "g" {
  name   = "g"
  labels = { env = "dev", owner = "data", "managed-by" = "terraform" }
}

# A provider the generated tag list (tagtypes.txt) doesn't know.
resource "acme_widget" "w" {
  name = "w"
}
