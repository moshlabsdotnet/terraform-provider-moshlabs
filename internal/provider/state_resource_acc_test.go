// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/moshlabsdotnet/terraform-provider-moshlabs/internal/provider/store"
)

func TestAccStateResource_NullKeepsDeclaredType(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(store.NewMemory()),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
variable "backend" {
  type = object({
    gcs = optional(object({ bucket = string }))
    s3  = optional(object({ bucket = string, region = string }))
  })
  default = { gcs = { bucket = "state" } }
}

resource "moshlabs_state" "this" {
  name  = "platform"
  value = { spec = { backend = var.backend } }
}
`,
				Check: resource.TestCheckResourceAttrWith("moshlabs_state.this", "json", func(v string) error {
					var doc struct {
						Outputs map[string]struct {
							Type []json.RawMessage `json:"type"`
						} `json:"outputs"`
					}
					if err := json.Unmarshal([]byte(v), &doc); err != nil {
						return err
					}
					var spec map[string][]json.RawMessage
					var backend map[string][]json.RawMessage
					var attrs map[string]json.RawMessage
					if err := json.Unmarshal(doc.Outputs["platform"].Type[1], &spec); err != nil {
						return err
					}
					if err := json.Unmarshal(spec["spec"][1], &backend); err != nil {
						return err
					}
					if err := json.Unmarshal(backend["backend"][1], &attrs); err != nil {
						return err
					}
					var s3 interface{}
					if err := json.Unmarshal(attrs["s3"], &s3); err != nil {
						return err
					}
					want := []interface{}{"object", map[string]interface{}{"bucket": "string", "region": "string"}}
					if !reflect.DeepEqual(s3, want) {
						return fmt.Errorf("s3 type = %#v, want %#v", s3, want)
					}
					return nil
				}),
			},
		},
	})
}
