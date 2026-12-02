// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/moshlabsdotnet/terraform-provider-moshlabs/internal/provider/store"
)

func referenceDocument() *contextDocument {
	d := newContextDocument()
	must := func(id string, md map[string]string) {
		c, err := parseContextID(id)
		if err != nil {
			panic(err)
		}
		if err := d.setEntry(c, contextEntry{Metadata: md}); err != nil {
			panic(err)
		}
	}
	plat := sm("organization", "acme.com", "status", "ACTIVE", "control_plane", "core")
	dev := sm("ecosystem", "development", "cloud", "gcp")
	prod := sm("ecosystem", "production", "cloud", "gcp")

	for _, p := range []string{"app", "core", "edge"} {
		must(p, plat)
	}
	must("app/app-dev", dev)
	must("app/app-prod", prod)
	for _, e := range []string{"dev", "staging"} {
		must("app/app-dev/"+e, nil)
		for _, s := range []string{"orders", "billing"} {
			must("app/app-dev/"+e+"/"+s, nil)
		}
	}
	must("app/app-dev/dev/ledger", nil)
	must("app/app-prod/prod", nil)
	must("app/app-prod/prod/billing", nil)

	must("core/core-dev", dev)
	must("core/core-dev/dev", nil)
	must("core/core-dev/dev/ledger", nil)
	must("core/core-prod", prod)
	must("core/core-prod/prod", nil)
	must("core/core-prod/prod/ledger", nil)

	must("edge/edge-dev", dev)
	must("edge/edge-dev/qa", nil)
	must("edge/edge-dev/uat", nil)
	must("edge/edge-prod", prod)
	must("edge/edge-prod-eu", prod)
	return d
}

func TestReferenceDocumentIsValid(t *testing.T) {
	if err := validateDocument(referenceDocument()); err != nil {
		t.Fatal(err)
	}
}

func TestParseReference(t *testing.T) {
	tests := []struct {
		in      string
		want    reference
		wantErr string
	}{
		{"", reference{}, ""},
		{"#audit", reference{Name: "audit"}, ""},
		{"..", reference{Ups: 1}, ""},
		{"../..#events", reference{Ups: 2, Name: "events"}, ""},
		{"../billing#invoices", reference{Ups: 1, Segments: []string{"billing"}, Name: "invoices"}, ""},
		{"/", reference{Absolute: true}, ""},
		{"/app-prod/prod/billing", reference{Absolute: true, Segments: []string{"app-prod", "prod", "billing"}}, ""},
		{"core:", reference{Platform: "core"}, ""},
		{"core:../ledger", reference{Platform: "core", Ups: 1, Segments: []string{"ledger"}}, ""},
		{"core:/core-prod/prod/ledger#tx", reference{Platform: "core", Absolute: true, Segments: []string{"core-prod", "prod", "ledger"}, Name: "tx"}, ""},
		{"billing#invoices", reference{Segments: []string{"billing"}, Name: "invoices"}, ""},
		{"./billing", reference{Child: true, Segments: []string{"billing"}}, ""},
		{"core:./prod/ledger", reference{Platform: "core", Child: true, Segments: []string{"prod", "ledger"}}, ""},

		{"#", reference{}, "name"},
		{"#Bad", reference{}, "name"},
		{"#-x", reference{}, "name"},
		{"a#b#c", reference{}, "name"},
		{"a:b:c", reference{}, "expected [platform:][path][#name]"},
		{"Core:x", reference{}, "platform name"},
		{"../", reference{}, "empty path segment"},
		{"..//x", reference{}, "empty path segment"},
		{"//x", reference{}, "empty path segment"},
		{"/a/../b", reference{}, "absolute path"},
		{"x/../y", reference{}, "may only lead"},
		{".", reference{}, `"./" must be followed by a child`},
		{"./", reference{}, "empty path segment"},
		{"./..", reference{}, "may only lead"},
		{"../.", reference{}, `"." may only lead`},
		{"x/./y", reference{}, `"." may only lead`},
		{"/./x", reference{}, `"." may only lead`},
		{"a/b/c/d", reference{}, "too many"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := parseReference(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseReference = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestResolveReference(t *testing.T) {
	d := referenceDocument()
	tests := []struct {
		from    string
		ref     string
		want    string
		wantErr string
	}{
		{"app/app-dev/dev/orders", "", "app/app-dev/dev/orders", ""},
		{"app/app-dev/dev/orders", "#audit", "app/app-dev/dev/orders#audit", ""},
		{"app/app-dev/dev/orders", "../billing", "app/app-dev/dev/billing", ""},
		{"app/app-dev/dev/orders", "../billing#invoices", "app/app-dev/dev/billing#invoices", ""},
		{"app/app-dev/dev/orders", "..#events", "app/app-dev/dev#events", ""},
		{"app/app-dev/dev/orders", "../..#events", "app/app-dev#events", ""},
		{"app/app-dev/dev/orders", "../../..#events", "app#events", ""},
		{"app/app-dev/dev/orders", "../../staging/billing", "app/app-dev/staging/billing", ""},
		{"app/app-dev/dev/orders", "/app-prod/prod/billing", "app/app-prod/prod/billing", ""},
		{"app/app-dev/dev/orders", "/#events", "app#events", ""},
		{"app/app-dev/dev/orders", "/core-prod/prod/ledger", "core/core-prod/prod/ledger", ""},
		{"app/app-dev/dev/orders", "core:/core-prod/prod/ledger", "core/core-prod/prod/ledger", ""},
		{"app/app-dev/dev/orders", "core:/#events", "core#events", ""},
		{"app/app-dev/dev/orders", "app:../billing", "app/app-dev/dev/billing", ""},
		{"app/app-dev/dev/orders", "billing", "app/app-dev/dev/billing", ""},
		{"app/app-dev/dev/orders", "billing#invoices", "app/app-dev/dev/billing#invoices", ""},
		{"app/app-dev/dev/orders", "app:billing", "app/app-dev/dev/billing", ""},
		{"app/app-dev/dev", "staging", "app/app-dev/staging", ""},
		{"app/app-dev/dev", "staging/billing", "app/app-dev/staging/billing", ""},
		{"app/app-dev/dev", "prod/billing#x", "app/app-prod/prod/billing#x", ""},
		{"app/app-dev/dev", "./billing", "app/app-dev/dev/billing", ""},
		{"app/app-dev", "app-prod/prod", "app/app-prod/prod", ""},
		{"app/app-dev", "./dev/orders", "app/app-dev/dev/orders", ""},
		{"app", "./app-dev/dev", "app/app-dev/dev", ""},

		{"app/app-dev/dev/orders", "core:../ledger", "core/core-dev/dev/ledger", ""},
		{"app/app-dev/dev/orders", "core:..#events", "core/core-dev/dev#events", ""},
		{"app/app-dev/dev/orders", "core:../..#events", "core/core-dev#events", ""},
		{"app/app-dev/dev/orders", "core:../../..#events", "core#events", ""},
		{"app/app-dev/dev/ledger", "core:", "core/core-dev/dev/ledger", ""},
		{"app/app-dev/dev/ledger", "core:#tx", "core/core-dev/dev/ledger#tx", ""},
		{"app/app-dev/staging/orders", "core:../ledger", "core/core-dev/dev/ledger", ""},
		{"app/app-prod/prod/billing", "core:../ledger", "core/core-prod/prod/ledger", ""},
		{"app/app-prod", "core:./prod/ledger", "core/core-prod/prod/ledger", ""},
		{"app/app-dev/dev/orders", "core:ledger", "core/core-dev/dev/ledger", ""},
		{"app/app-dev/dev/orders", "core:ledger#tx", "core/core-dev/dev/ledger#tx", ""},
		{"app/app-dev/staging/orders", "core:ledger", "core/core-dev/dev/ledger", ""},
		{"app/app-prod/prod/billing", "core:ledger", "core/core-prod/prod/ledger", ""},
		{"app/app-dev/dev", "core:prod/ledger", "core/core-prod/prod/ledger", ""},
		{"app/app-dev", "core:core-prod/prod", "core/core-prod/prod", ""},
		{"app/app-dev/staging/orders", "billing", "app/app-dev/staging/billing", ""},

		{"app/app-dev/dev/orders", "billing/x", "", `"x" would be below service scope; services have no children`},
		{"app/app-dev/dev/orders", "staging/billing", "", `"billing" would be below service scope`},
		{"app/app-dev/dev/orders", "./x", "", `"x" would be below service scope`},
		{"app/app-dev/dev", "staging/billing/x", "", `"x" would be below service scope; services have no children`},
		{"app", "core", "", `platforms have no siblings; use "core:"`},
		{"app/app-dev/dev/orders", "payments", "", `"app/app-dev/dev/payments" not found`},
		{"app/app-dev/dev/orders", "Bad_Name", "", "service name"},
		{"app/app-dev/dev", "nope", "", `environment "nope" not found in platform "app"`},
		{"app/app-dev", "nope", "", `account "nope" not found in platform "app"`},
		{"app/app-dev", "core-dev", "", `account "core-dev" not found in platform "app"`},
		{"app/app-dev/dev/orders", "foo:x", "", `platform "foo" not found`},
		{"app/app-dev/dev/orders", "../../../..", "", "climbs above the platform"},
		{"app/app-dev/dev/orders", "../payments", "", `"app/app-dev/dev/payments" not found`},
		{"app/app-dev/dev/orders", "../Bad_Name", "", "service name"},
		{"app/app-dev/dev/orders", "/nope/dev", "", `account "nope" not found`},
		{"app/app-dev/dev/orders", "core:/app-prod/prod", "", `account "app-prod" belongs to platform "app", not "core"`},
		{"app/app-dev/dev/orders", "foo:../x", "", `platform "foo" not found`},
		{"app/app-dev/dev/orders", "core:", "", `has no service "orders"`},
		{"app/app-dev/dev/orders", "edge:..", "", `has no environment "dev" and 2 others`},
		{"app/app-prod/prod/billing", "edge:../..", "", `has 2 accounts with ecosystem "production"`},
		{"app/app-dev/dev/orders", "/app-dev/dev", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.from+" "+tt.ref, func(t *testing.T) {
			from, err := parseContextID(tt.from)
			if err != nil {
				t.Fatal(err)
			}
			r, err := parseReference(tt.ref)
			if err != nil {
				t.Fatal(err)
			}
			got, err := d.resolveReference(from, r)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" {
				return
			}
			if c := canonicalReference(got, r.Name); c != tt.want {
				t.Fatalf("canonical = %q, want %q", c, tt.want)
			}
		})
	}
}

func allContexts(d *contextDocument) []contextCoords {
	var out []contextCoords
	for _, p := range sortedKeys(d.Platforms) {
		out = append(out, contextCoords{Platform: p})
		for _, a := range sortedKeys(d.Platforms[p].Accounts) {
			out = append(out, contextCoords{Platform: p, Account: a})
			for _, e := range sortedKeys(d.Platforms[p].Accounts[a].Environments) {
				out = append(out, contextCoords{Platform: p, Account: a, Environment: e})
				for _, s := range sortedKeys(d.Platforms[p].Accounts[a].Environments[e].Services) {
					out = append(out, contextCoords{Platform: p, Account: a, Environment: e, Service: s})
				}
			}
		}
	}
	return out
}

func absoluteRef(c contextCoords, name string) string {
	ref := c.Platform + ":/" + strings.Join(c.names()[1:], "/")
	if name != "" {
		ref += "#" + name
	}
	return ref
}

func relativeRef(from, to contextCoords, name string) string {
	f, t := from.names(), to.names()
	common := 0
	for common < len(f) && common < len(t) && f[common] == t[common] {
		common++
	}
	var parts []string
	for range len(f) - common {
		parts = append(parts, "..")
	}
	if len(parts) == 0 && common < len(t) {
		parts = append(parts, ".")
	}
	parts = append(parts, t[common:]...)
	ref := strings.Join(parts, "/")
	if name != "" {
		ref += "#" + name
	}
	return ref
}

func siblingRef(from, to contextCoords, name string) (string, bool) {
	f, t := from.names(), to.names()
	depth := len(f) - 1
	if depth == 0 || len(t) <= depth {
		return "", false
	}
	if scopes[depth] == scopeService && !reflect.DeepEqual(f[:depth], t[:depth]) {
		return "", false
	}
	ref := strings.Join(t[depth:], "/")
	if name != "" {
		ref += "#" + name
	}
	return ref, true
}

func TestReference_CanonicalIsUnique(t *testing.T) {
	d := referenceDocument()
	nodes := allContexts(d)
	seen := map[string]string{}

	for _, target := range nodes {
		for _, name := range []string{"", "x", "events"} {
			want := canonicalReference(target, name)
			if prev, dup := seen[want]; dup {
				t.Fatalf("canonical %q produced by both %s and %s", want, prev, target.id())
			}
			seen[want] = target.id() + "#" + name

			for _, from := range nodes {
				refs := []string{absoluteRef(target, name)}
				if from.Platform == target.Platform {
					refs = append(refs, relativeRef(from, target, name))
					if s, ok := siblingRef(from, target, name); ok {
						refs = append(refs, s)
					}
				}
				for _, s := range refs {
					r, err := parseReference(s)
					if err != nil {
						t.Fatalf("parse %q: %v", s, err)
					}
					got, err := d.resolveReference(from, r)
					if err != nil {
						t.Fatalf("from %s, %q: %v", from.id(), s, err)
					}
					if c := canonicalReference(got, r.Name); c != want {
						t.Fatalf("from %s, %q resolved to %q, want %q", from.id(), s, c, want)
					}
				}
			}
		}
	}
}

func TestFindAccountPlatform_DuplicateIsAnError(t *testing.T) {
	d := referenceDocument()
	d.Platforms["core"].Accounts["app-dev"] = d.Platforms["app"].Accounts["app-dev"]
	r, err := parseReference("/app-dev/dev")
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.resolveReference(contextCoords{Platform: "app"}, r)
	if err == nil || !strings.Contains(err.Error(), `account "app-dev" exists in more than one platform`) {
		t.Fatalf("expected duplicate account error, got %v", err)
	}
}

func TestAccReferenceDataSource(t *testing.T) {
	st := store.NewMemory()
	if _, err := mutateContextDocument(context.Background(), st, func(d *contextDocument) error {
		d.Platforms = referenceDocument().Platforms
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	start := `from = { platform = "app", account = "app-dev", environment = "dev", service = "orders" }`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories(st),
		Steps: []resource.TestStep{
			{
				Config: testProviderBlock + `
data "moshlabs_reference" "sibling" {
  ref = "../billing#invoices"
  ` + start + `
}
data "moshlabs_reference" "platform" {
  ref = "core:ledger"
  ` + start + `
}
data "moshlabs_reference" "provider_platform" {
  ref = "/core-dev/dev"
}
data "moshlabs_reference" "account" {
  ref = "../.."
  ` + start + `
}
data "moshlabs_reference" "chained" {
  ref  = "../../staging/orders"
  from = data.moshlabs_reference.sibling.context
}
data "moshlabs_context" "start" {
  account     = "app-dev"
  environment = "dev"
  service     = "orders"
  platform    = "app"
}
data "moshlabs_reference" "from_context_data_source" {
  ref  = "..#events"
  from = data.moshlabs_context.start
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "canonical", "app/app-dev/dev/billing#invoices"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "name", "invoices"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "context.platform", "app"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "context.service", "billing"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "context.scope", "service"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "context.metadata.ecosystem", "development"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "context.labels.service", "billing"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.platform", "canonical", "core/core-dev/dev/ledger"),
					resource.TestCheckNoResourceAttr("data.moshlabs_reference.platform", "name"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.provider_platform", "canonical", "core/core-dev/dev"),
					resource.TestCheckNoResourceAttr("data.moshlabs_reference.provider_platform", "context.service"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.chained", "canonical", "app/app-dev/staging/orders"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.from_context_data_source", "canonical", "app/app-dev/dev#events"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "resource.name", "invoices"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "resource.delimiter", "-"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "resource.scoped", "true"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "resource.root_scope", "environment"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.sibling", "resource.result", "dev-billing-invoices"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.platform", "resource.result", "dev-ledger"),
					resource.TestCheckNoResourceAttr("data.moshlabs_reference.platform", "resource.name"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.provider_platform", "resource.result", "dev"),
					resource.TestCheckResourceAttr("data.moshlabs_reference.from_context_data_source", "resource.result", "dev-events"),
					resource.TestCheckNoResourceAttr("data.moshlabs_reference.account", "resource.result"),
				),
			},
			{
				Config: testProviderBlock + `
data "moshlabs_reference" "bad" {
  ref = "billing/x"
  ` + start + `
}
`,
				ExpectError: regexp.MustCompile(`services have no\s+children`),
			},
		},
	})
}
