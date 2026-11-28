# Copyright 2026 Mosh Labs
# SPDX-License-Identifier: Apache-2.0

resource "moshlabs_context" "platform" {
  metadata = {
    organization  = "acme.com"
    status        = "ACTIVE"
    control_plane = "core"
  }
}

resource "moshlabs_context" "account" {
  init    = moshlabs_context.platform.context
  account = "acme-prod"
  metadata = {
    ecosystem = "production"
    cloud     = "gcp"
    region    = "us-east1"
  }
  annotations = {
    "cloud.moshlabs.net/gcp/project_id" = "acme-prod-4f2a"
  }
}

resource "moshlabs_context" "environment" {
  init        = moshlabs_context.account.context
  environment = "prod"
}

resource "moshlabs_context" "service" {
  init    = moshlabs_context.environment.context
  service = "api"
  metadata = {
    version = "1.2.3"
  }
}

output "service_labels" {
  value = moshlabs_context.service.context.labels
}
