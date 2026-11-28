# Copyright 2026 Mosh Labs
# SPDX-License-Identifier: Apache-2.0

data "moshlabs_context" "service" {
  account     = "acme-prod"
  environment = "prod"
  service     = "api"
}

# Environment names are unique within a platform, so the account can be
# omitted. scope returns a higher level of the located context.
data "moshlabs_context" "account_of_prod" {
  environment = "prod"
  scope       = "account"
}

# Any platform in the organization can be read.
data "moshlabs_context" "spoke" {
  platform = "edge"
}

output "project_id" {
  value = data.moshlabs_context.service.annotations["cloud.moshlabs.net/gcp/project_id"]
}
