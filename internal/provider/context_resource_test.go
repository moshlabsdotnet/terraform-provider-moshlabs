// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/moshlabsdotnet/terraform-provider-moshlabs/internal/provider/store"
)

func testFactories(st store.Store) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"moshlabs": providerserver.NewProtocol6WithError(&MoshlabsProvider{version: "test", store: st}),
	}
}

const testProviderBlock = `
provider "moshlabs" {
  platform = "core"
}
`

const testHierarchy = testProviderBlock + `
resource "moshlabs_context" "platform" {
  metadata = {
    organization  = "moshlabs.net"
    status        = "ACTIVE"
    control_plane = "core"
  }
}

resource "moshlabs_context" "account" {
  init    = moshlabs_context.platform.context
  account = "moshlabs-dev"
  metadata = {
    ecosystem = "development"
    cloud     = "gcp"
    region    = "%s"
  }
  annotations = {
    "cloud.moshlabs.net/gcp/project_id" = "moshlabs-dev-a1b2"
  }
}

resource "moshlabs_context" "environment" {
  init        = moshlabs_context.account.context
  environment = "staging"
}

resource "moshlabs_context" "service" {
  init    = moshlabs_context.environment.context
  service = "api"
  metadata = {
    version = "1.4.0"
  }
}

data "moshlabs_context" "account_of_staging" {
  environment = "staging"
  scope       = "account"
  depends_on  = [moshlabs_context.service]
}
`

func hierarchy(region string) string {
	return fmt.Sprintf(testHierarchy, region)
}

func injectContext(t *testing.T, st store.Store, c contextCoords, e contextEntry) {
	t.Helper()
	if _, err := mutateContextDocument(context.Background(), st, func(d *contextDocument) error {
		return d.setEntry(c, e)
	}); err != nil {
		t.Fatal(err)
	}
}

func removeContext(t *testing.T, st store.Store, c contextCoords) {
	t.Helper()
	if _, err := mutateContextDocument(context.Background(), st, func(d *contextDocument) error {
		return d.removeEntry(c)
	}); err != nil {
		t.Fatal(err)
	}
}

func checkStored(st store.Store, id string, check func(*contextEntry) bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		d, _, err := loadContextDocument(context.Background(), st)
		if err != nil {
			return err
		}
		c, _ := parseContextID(id)
		if e := d.entry(c); e == nil || !check(e) {
			return fmt.Errorf("context.json entry %q did not match: %+v", id, e)
		}
		return nil
	}
}

func TestAccContextResource_Lifecycle(t *testing.T) {
	st := store.NewMemory()
	qa := contextCoords{Platform: "core", Account: "moshlabs-dev", Environment: "qa"}

	known := func(address string, value string, keys ...string) plancheck.PlanCheck {
		p := tfjsonpath.New("context")
		for _, k := range keys {
			p = p.AtMapKey(k)
		}
		return plancheck.ExpectKnownValue(address, p, knownvalue.StringExact(value))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: hierarchy("us-east1"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						known("moshlabs_context.service", "us-east1", "metadata", "region"),
						known("moshlabs_context.service", "1.4.0", "metadata", "version"),
						known("moshlabs_context.service", "staging", "labels", "env"),
						known("moshlabs_context.service", "development", "labels", "ecosystem"),
						known("moshlabs_context.service", "moshlabs-dev-a1b2", "annotations", "cloud.moshlabs.net/gcp/project_id"),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("moshlabs_context.service", "id", "core/moshlabs-dev/staging/api"),
					resource.TestCheckResourceAttr("moshlabs_context.service", "context.scope", "service"),
					resource.TestCheckResourceAttr("moshlabs_context.service", "context.metadata.ecosystem", "development"),
					resource.TestCheckResourceAttr("moshlabs_context.service", "context.metadata.region", "us-east1"),
					resource.TestCheckResourceAttr("moshlabs_context.service", "context.labels.env", "staging"),
					resource.TestCheckResourceAttr("moshlabs_context.service", "context.annotations.cloud.moshlabs.net/gcp/project_id", "moshlabs-dev-a1b2"),
					resource.TestCheckResourceAttr("data.moshlabs_context.account_of_staging", "scope", "account"),
					resource.TestCheckResourceAttr("data.moshlabs_context.account_of_staging", "account", "moshlabs-dev"),
					resource.TestCheckNoResourceAttr("data.moshlabs_context.account_of_staging", "environment"),
					resource.TestCheckResourceAttr("data.moshlabs_context.account_of_staging", "metadata.cloud", "gcp"),
					checkStored(st, "core/moshlabs-dev", func(e *contextEntry) bool {
						return e.Metadata["region"] == "us-east1" && e.Annotations["cloud.moshlabs.net/gcp/project_id"] == "moshlabs-dev-a1b2"
					}),
				),
			},
			{
				Config: hierarchy("us-west1"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("moshlabs_context.service", plancheck.ResourceActionUpdate),
						known("moshlabs_context.account", "us-west1", "metadata", "region"),
						known("moshlabs_context.service", "us-west1", "metadata", "region"),
						known("moshlabs_context.service", "api", "labels", "service"),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("moshlabs_context.service", "context.metadata.region", "us-west1"),
					resource.TestCheckResourceAttr("moshlabs_context.account", "context.metadata.region", "us-west1"),
					checkStored(st, "core/moshlabs-dev", func(e *contextEntry) bool { return e.Metadata["region"] == "us-west1" }),
				),
			},
			{
				ResourceName:      "moshlabs_context.account",
				ImportState:       true,
				ImportStateId:     "core/moshlabs-dev",
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"init",
					"account",
				},
			},
			{
				PreConfig:   func() { injectContext(t, st, qa, contextEntry{}) },
				Config:      testProviderBlock,
				ExpectError: regexp.MustCompile(`still has children`),
			},
			{
				PreConfig: func() { removeContext(t, st, qa) },
				Config:    hierarchy("us-west1"),
			},
		},
	})
}

const testAnnotations = testProviderBlock + `
resource "moshlabs_context" "platform" {
  metadata = {
    organization  = "moshlabs.net"
    status        = "ACTIVE"
    control_plane = "core"
  }
}

resource "moshlabs_context" "account" {
  init        = moshlabs_context.platform.context
  account     = "moshlabs-dev"
  annotations = %s
  metadata = {
    ecosystem = "development"
    cloud     = "gcp"
  }
}
`

func TestAccContextResource_AnnotationChangeKeepsContextKnown(t *testing.T) {
	st := store.NewMemory()
	keepsMetadataKnown := plancheck.ExpectKnownValue("moshlabs_context.account",
		tfjsonpath.New("context").AtMapKey("metadata").AtMapKey("cloud"), knownvalue.StringExact("gcp"))
	keepsLabelsKnown := plancheck.ExpectKnownValue("moshlabs_context.account",
		tfjsonpath.New("context").AtMapKey("labels").AtMapKey("account"), knownvalue.StringExact("moshlabs-dev"))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(testAnnotations, "null"),
			},
			{
				Config: fmt.Sprintf(testAnnotations, `{ "cloud.moshlabs.net/gcp/project_id" = "moshlabs-dev-a1b2" }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("moshlabs_context.account", plancheck.ResourceActionUpdate),
						keepsMetadataKnown,
						keepsLabelsKnown,
					},
				},
				Check: resource.TestCheckResourceAttr("moshlabs_context.account", "context.annotations.cloud.moshlabs.net/gcp/project_id", "moshlabs-dev-a1b2"),
			},
			{
				Config: fmt.Sprintf(testAnnotations, "null"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("moshlabs_context.account", plancheck.ResourceActionUpdate),
						keepsMetadataKnown,
						keepsLabelsKnown,
					},
				},
				Check: resource.TestCheckNoResourceAttr("moshlabs_context.account", "context.annotations.cloud.moshlabs.net/gcp/project_id"),
			},
		},
	})
}

func TestAccContextResource_StoredParentKnownAtPlan(t *testing.T) {
	st := store.NewMemory()
	injectContext(t, st, contextCoords{Platform: "core"}, contextEntry{Metadata: sm("organization", "moshlabs.net", "status", "ACTIVE", "control_plane", "core")})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
resource "moshlabs_context" "account" {
  init     = { platform = "core" }
  account  = "moshlabs-dev"
  metadata = { ecosystem = "development", cloud = "gcp" }
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue("moshlabs_context.account",
							tfjsonpath.New("context").AtMapKey("metadata").AtMapKey("organization"), knownvalue.StringExact("moshlabs.net")),
						plancheck.ExpectKnownValue("moshlabs_context.account",
							tfjsonpath.New("context").AtMapKey("labels").AtMapKey("terraform"), knownvalue.StringExact("true")),
					},
				},
			},
		},
	})
}

func TestAccContextResource_UnknownInputStaysPending(t *testing.T) {
	st := store.NewMemory()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
resource "terraform_data" "project" {}

resource "moshlabs_context" "platform" {
  metadata = { organization = "moshlabs.net", status = "ACTIVE", control_plane = "core" }
}

resource "moshlabs_context" "account" {
  init     = moshlabs_context.platform.context
  account  = "moshlabs-dev"
  metadata = { ecosystem = "development", cloud = "gcp" }
  annotations = {
    "cloud.moshlabs.net/gcp/project_id" = terraform_data.project.id
  }
}

resource "moshlabs_context" "environment" {
  init        = moshlabs_context.account.context
  environment = "staging"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue("moshlabs_context.platform",
							tfjsonpath.New("context").AtMapKey("labels").AtMapKey("platform"), knownvalue.StringExact("core")),
						plancheck.ExpectUnknownValue("moshlabs_context.account", tfjsonpath.New("context").AtMapKey("labels")),
						plancheck.ExpectUnknownValue("moshlabs_context.environment", tfjsonpath.New("context").AtMapKey("labels")),
					},
				},
				Check: resource.TestCheckResourceAttr("moshlabs_context.environment", "context.labels.environment", "staging"),
			},
		},
	})
}

func TestAccContextResource_Errors(t *testing.T) {
	st := store.NewMemory()
	injectContext(t, st, contextCoords{Platform: "core"}, contextEntry{Metadata: sm("organization", "moshlabs.net", "status", "ACTIVE", "control_plane", "core")})

	account := func(ecosystem string) string {
		return testProviderBlock + `
resource "moshlabs_context" "account" {
  account  = "moshlabs"
  metadata = { ecosystem = "` + ecosystem + `", cloud = "aws" }
}
`
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
resource "moshlabs_context" "platform" {
  metadata = { organization = "moshlabs.net", status = "ACTIVE", control_plane = "core" }
}
`,
				ExpectError: regexp.MustCompile(`already exists in context.json`),
			},
			{
				Config: testProviderBlock + `
resource "moshlabs_context" "orphan" {
  account     = "nope"
  environment = "prod"
}
`,
				ExpectError: regexp.MustCompile(`parent account "core/nope" does\s+not\s+exist`),
			},
			{
				Config: testProviderBlock + `
resource "moshlabs_context" "bad" {
  account  = "moshlabs"
  metadata = { ecosystem = "production", cloud = "azure", owner = "me" }
  annotations = { project_id = "x" }
}
`,
				ExpectError: regexp.MustCompile(`(?s)"cloud" must be one of.*"owner" is not\s+allowed.*annotation key "project_id" is\s+invalid`),
			},
			{
				Config:      testProviderBlock + `data "moshlabs_context" "missing" { environment = "prod" }`,
				ExpectError: regexp.MustCompile(`environment "prod" not found in\s+platform\s+"core"`),
			},
			{
				Config: testProviderBlock + `
resource "moshlabs_context" "foreign" {
  init    = { platform = "spoke" }
  account = "x-acct"
}
`,
				ExpectError: regexp.MustCompile(`init belongs to platform "spoke"`),
			},
			{
				Config: account("production"),
			},
			{
				Config:      account("development"),
				ExpectError: regexp.MustCompile(`"ecosystem" is immutable`),
			},
			{
				Config: account("production"),
			},
		},
	})
}

func TestAccContextDataSource_OtherPlatform(t *testing.T) {
	st := store.NewMemory()
	injectContext(t, st, contextCoords{Platform: "core"}, contextEntry{Metadata: sm("organization", "moshlabs.net", "status", "ACTIVE", "control_plane", "core")})
	injectContext(t, st, contextCoords{Platform: "spoke"}, contextEntry{Metadata: sm("organization", "moshlabs.net", "status", "INACTIVE", "control_plane", "core")})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `data "moshlabs_context" "spoke" { platform = "spoke" }`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.moshlabs_context.spoke", "platform", "spoke"),
					resource.TestCheckResourceAttr("data.moshlabs_context.spoke", "metadata.status", "INACTIVE"),
				),
			},
		},
	})
}
