// Backblaze B2: the VOD bucket that re-packer delivers packaged HLS to
// (docs/b2-delivery.md), and scoped application keys for its users.
//
// The b2 provider authenticates with an admin key (one that can manage buckets
// and keys) from B2_APPLICATION_KEY_ID / B2_APPLICATION_KEY in the environment
// of whoever runs terraform. var.b2 = null (dev/sta) creates nothing.

locals {
  b2_enabled  = var.b2 != null
  b2_endpoint = local.b2_enabled ? "https://s3.${var.b2.region}.backblazeb2.com" : null
  b2_bucket   = one(b2_bucket.vod[*])

  // Plain env for every B2 user; the key itself goes through Secret Manager.
  b2_env = local.b2_enabled ? {
    B2_ENDPOINT = local.b2_endpoint
    B2_REGION   = var.b2.region
    B2_BUCKET   = var.b2.bucket
  } : {}
}

// Created by hand before Terraform; imported (import id = bucket id).
resource "b2_bucket" "vod" {
  count       = local.b2_enabled ? 1 : 0
  bucket_name = var.b2.bucket
  bucket_type = "allPrivate"

  default_server_side_encryption {
    mode      = "SSE-B2"
    algorithm = "AES256"
  }

  // Deleted or overwritten files are gone for good after a day, and so are
  // the parts of multipart uploads that never finished.
  lifecycle_rules {
    file_name_prefix                                       = ""
    days_from_hiding_to_deleting                           = 1
    days_from_starting_to_canceling_unfinished_large_files = 1
  }

  lifecycle {
    prevent_destroy = true
  }
}

// Background worker: B2 ingest reads and heads package files; the assets
// cleanup lists and deletes whole package folders. It never writes.
resource "b2_application_key" "background_worker" {
  count      = local.b2_enabled ? 1 : 0
  key_name   = "btv-${var.env}-background-worker"
  bucket_ids = [local.b2_bucket.bucket_id]
  capabilities = [
    "listBuckets",
    "listFiles",
    "readFiles",
    "deleteFiles",
  ]
}

// re-packer: uploads packages (PutObject, multipart), lists and reads them
// back, and deletes a prefix when it repackages.
resource "b2_application_key" "re_packer" {
  count      = local.b2_enabled ? 1 : 0
  key_name   = "btv-${var.env}-re-packer"
  bucket_ids = [local.b2_bucket.bucket_id]
  capabilities = [
    "listBuckets",
    "listFiles",
    "readFiles",
    "writeFiles",
    "deleteFiles",
  ]
}

resource "local_sensitive_file" "re_packer_b2_key" {
  count = local.b2_enabled ? 1 : 0
  content = join("", [for k, v in merge(local.b2_env, {
    B2_KEY_ID  = b2_application_key.re_packer[0].application_key_id
    B2_APP_KEY = b2_application_key.re_packer[0].application_key
  }) : "${k}=${v}\n"])
  filename = "${var.basepath}/keys/re-packer-b2.secret.env"
}
