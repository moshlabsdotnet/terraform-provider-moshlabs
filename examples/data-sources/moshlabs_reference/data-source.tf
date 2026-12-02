# Copyright 2026 Mosh Labs
# SPDX-License-Identifier: Apache-2.0

data "moshlabs_reference" "invoices" {
  ref  = "billing#invoices"
  from = var.context
}

data "moshlabs_reference" "ledger" {
  ref  = "core:ledger"
  from = var.context
}

data "moshlabs_reference" "prod_ledger" {
  ref = "/acme-prod/prod/ledger"
}

output "invoices" {
  value = data.moshlabs_reference.invoices.canonical
}

output "invoices_topic_name" {
  value = data.moshlabs_reference.invoices.resource.result
}

output "ledger_project_id" {
  value = data.moshlabs_reference.ledger.context.annotations["cloud.moshlabs.net/gcp/project_id"]
}
