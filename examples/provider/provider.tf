# Copyright 2026 Mosh Labs
# SPDX-License-Identifier: Apache-2.0

terraform {
  required_providers {
    moshlabs = {
      source  = "moshlabsdotnet/moshlabs"
      version = "~> 2.0"
    }
  }
}

provider "moshlabs" {
  platform = "core"
  backend = {
    gcs = { bucket = "acme-context" }
  }
}

# Or, with the organization's context.json in S3:
# provider "moshlabs" {
#   platform = "core"
#   backend = {
#     s3 = { bucket = "acme-context", region = "us-east-1" }
#   }
# }
