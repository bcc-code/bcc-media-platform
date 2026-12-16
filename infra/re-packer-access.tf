// re-packer (github.com/bcc-code/re-packer) re-packages VOD assets from the
// storage bucket into HLS-CMAF on Backblaze B2. In AWS it only reads the
// storage bucket: it lists <main_storage_path>/stream/ and reads the SMIL,
// renditions, subtitles and the download files (assetfiles). It writes
// nothing to AWS. In GCP it only publishes asset.b2.delivered to the
// background_worker topic (binding in background-jobs.tf).

resource "google_service_account" "re_packer" {
  project      = google_project.brunstadtv.project_id
  account_id   = "re-packer"
  display_name = "re-packer: publishes asset.b2.delivered"
}

resource "google_service_account_key" "re_packer" {
  service_account_id = google_service_account.re_packer.name
}

resource "local_file" "re_packer_google_key" {
  content              = base64decode(google_service_account_key.re_packer.private_key)
  filename             = "${var.basepath}/keys/re-packer-google.secret.json"
  directory_permission = "0700"
  file_permission      = "0600"
}

resource "aws_iam_user" "re-packer" {
  name = "re-packer-${var.env}"
  path = "/terraform/"

  tags = {
    Environment = var.env
  }
}

resource "aws_iam_access_key" "re-packer" {
  user = aws_iam_user.re-packer.name
}

resource "aws_iam_policy" "re-packer-storage-read" {
  name        = "re-packer-storage-read-${var.env}"
  path        = "/buckets/"
  description = "re-packer: list and read the VOD asset storage bucket"

  tags = {
    Environment = var.env
  }

  policy = jsonencode(
    {
      Version : "2012-10-17",
      Statement : [
        {
          Sid : "ListStorageBucket",
          Effect : "Allow",
          Action : "s3:ListBucket",
          Resource : "arn:aws:s3:::${aws_s3_bucket.vod-asset-storage-bucket.bucket}"
        },
        {
          // GetObject also covers HeadObject (size checks).
          Sid : "ReadStorageObjects",
          Effect : "Allow",
          Action : "s3:GetObject",
          Resource : "arn:aws:s3:::${aws_s3_bucket.vod-asset-storage-bucket.bucket}/*"
        }
      ]
  })
}

// Not aws_iam_policy_attachment: that resource is exclusive and would take
// over every attachment of the policy.
resource "aws_iam_user_policy_attachment" "re-packer-storage-read" {
  user       = aws_iam_user.re-packer.name
  policy_arn = aws_iam_policy.re-packer-storage-read.arn
}

resource "local_sensitive_file" "re-packer-key" {
  content  = "AWS_ACCESS_KEY_ID=${aws_iam_access_key.re-packer.id}\nAWS_SECRET_ACCESS_KEY=${aws_iam_access_key.re-packer.secret}\nAWS_REGION=${local.aws_region}\n"
  filename = "${var.basepath}/keys/re-packer.secret.env"
}
