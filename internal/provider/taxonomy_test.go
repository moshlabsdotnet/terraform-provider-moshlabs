// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"strings"
	"testing"
)

func validDocument() *contextDocument {
	d := newContextDocument()
	must := func(c contextCoords, e contextEntry) {
		if err := d.setEntry(c, e); err != nil {
			panic(err)
		}
	}
	must(contextCoords{Platform: "core"}, contextEntry{Metadata: sm("organization", "moshlabs.net", "status", "ACTIVE", "control_plane", "core")})
	must(contextCoords{Platform: "spoke"}, contextEntry{Metadata: sm("organization", "moshlabs.net", "status", "ACTIVE", "control_plane", "core")})
	must(contextCoords{Platform: "core", Account: "moshlabs-dev"}, contextEntry{
		Metadata:    sm("ecosystem", "development", "cloud", "gcp", "region", "us-east1"),
		Annotations: sm("cloud.moshlabs.net/gcp/project_id", "moshlabs-dev-a1b2"),
	})
	must(contextCoords{Platform: "core", Account: "moshlabs"}, contextEntry{Metadata: sm("ecosystem", "production", "cloud", "aws")})
	must(contextCoords{Platform: "core", Account: "moshlabs-dev", Environment: "staging"}, contextEntry{})
	must(contextCoords{Platform: "core", Account: "moshlabs-dev", Environment: "staging", Service: "api"}, contextEntry{Metadata: sm("version", "1.4.0")})
	return d
}

func TestValidateDocument_Valid(t *testing.T) {
	if err := validateDocument(validDocument()); err != nil {
		t.Fatalf("expected valid document, got:\n%v", err)
	}
	if err := validateDocument(newContextDocument()); err != nil {
		t.Fatalf("expected empty document to be valid, got:\n%v", err)
	}
}

func TestValidateDocument_Rules(t *testing.T) {
	plat := func(d *contextDocument, p string) *platformEntry { return d.Platforms[p] }
	acct := func(d *contextDocument, a string) *accountEntry { return d.Platforms["core"].Accounts[a] }
	env := func(d *contextDocument) *environmentEntry { return acct(d, "moshlabs-dev").Environments["staging"] }

	tests := []struct {
		rule   string
		mutate func(d *contextDocument)
		want   string
	}{
		{"B1 platform name charset", func(d *contextDocument) {
			d.Platforms["Core_1"] = d.Platforms["spoke"]
			delete(d.Platforms, "spoke")
		}, `platform name "Core_1" is invalid`},
		{"B1 platform name length", func(d *contextDocument) {
			d.Platforms["abcdefghijklm"] = d.Platforms["spoke"]
			delete(d.Platforms, "spoke")
		}, `platform name "abcdefghijklm" is invalid`},
		{"B2 account name", func(d *contextDocument) {
			plat(d, "core").Accounts["bad-"] = acct(d, "moshlabs")
		}, `account name "bad-" is invalid`},
		{"B3 environment name length", func(d *contextDocument) {
			acct(d, "moshlabs").Environments["abcdefghijklmnopqrs"] = &environmentEntry{contextEntry: normalizeEntry(contextEntry{})}
		}, `environment name "abcdefghijklmnopqrs" is invalid`},
		{"B4 service name too short", func(d *contextDocument) {
			env(d).Services["ab"] = &serviceEntry{contextEntry: normalizeEntry(contextEntry{})}
		}, `service name "ab" is invalid`},
		{"B5 account unique across organization", func(d *contextDocument) {
			plat(d, "spoke").Accounts["moshlabs"] = &accountEntry{contextEntry: normalizeEntry(contextEntry{Metadata: sm("ecosystem", "production", "cloud", "aws")})}
		}, `account names must be unique across the organization`},
		{"B8 environment unique within platform", func(d *contextDocument) {
			acct(d, "moshlabs").Environments["staging"] = &environmentEntry{contextEntry: normalizeEntry(contextEntry{})}
		}, `environment names must be unique within a platform`},
		{"C1 organization required", func(d *contextDocument) {
			delete(plat(d, "spoke").Metadata, "organization")
		}, `platform metadata "organization" is required`},
		{"C2 status values", func(d *contextDocument) {
			plat(d, "spoke").Metadata["status"] = "active"
		}, `platform metadata "status" must be one of "ACTIVE", "INACTIVE"`},
		{"C3 control_plane required", func(d *contextDocument) {
			delete(plat(d, "spoke").Metadata, "control_plane")
		}, `platform metadata "control_plane" is required`},
		{"C4 ecosystem values", func(d *contextDocument) {
			acct(d, "moshlabs").Metadata["ecosystem"] = "staging"
		}, `account metadata "ecosystem" must be one of "production", "development"`},
		{"C5 cloud required", func(d *contextDocument) {
			delete(acct(d, "moshlabs").Metadata, "cloud")
		}, `account metadata "cloud" is required`},
		{"C5 cloud values", func(d *contextDocument) {
			acct(d, "moshlabs").Metadata["cloud"] = "azure"
		}, `account metadata "cloud" must be one of "gcp", "aws"`},
		{"C9 undeclared key", func(d *contextDocument) {
			env(d).Metadata["ecosystem"] = "production"
		}, `environment metadata "ecosystem" is not allowed`},
		{"C9 empty value", func(d *contextDocument) {
			env(d).Metadata["region"] = ""
		}, `environment metadata "region" must not be empty`},
		{"C10 reserved key", func(d *contextDocument) {
			env(d).Metadata["scope"] = "service"
		}, `environment metadata "scope" is reserved`},
		{"D1 one organization", func(d *contextDocument) {
			plat(d, "spoke").Metadata["organization"] = "other.net"
		}, `all platforms must belong to the same organization`},
		{"D2 one control plane", func(d *contextDocument) {
			plat(d, "spoke").Metadata["control_plane"] = "spoke"
		}, `all platforms must name the same control_plane`},
		{"D2/D3 control plane exists", func(d *contextDocument) {
			for _, p := range d.Platforms {
				p.Metadata["control_plane"] = "hub"
			}
		}, `control_plane "hub" named by`},
		{"E2 annotation key format", func(d *contextDocument) {
			env(d).Annotations["project_id"] = "x"
		}, `annotation key "project_id" is invalid`},
		{"E2 annotation uppercase prefix", func(d *contextDocument) {
			env(d).Annotations["Cloud.moshlabs.net/gcp/project_id"] = "x"
		}, `prefix must be a lowercase DNS subdomain`},
		{"version", func(d *contextDocument) {
			d.Version = 2
		}, `unsupported context.json version 2`},
	}
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			d := validDocument()
			tt.mutate(d)
			err := validateDocument(d)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got:\n%v", tt.want, err)
			}
		})
	}
}

func TestValidateAnnotationKey(t *testing.T) {
	valid := []string{
		"cloud.moshlabs.net/gcp/project_id",
		"example.com/a",
		"a/b.c-d_e",
		"x.y/1/2/3",
	}
	invalid := []string{
		"",
		"noslash",
		"/path",
		"prefix/",
		"pre_fix.com/a",
		"example.com/a//b",
		"example.com/-a",
		"example.com/A",
		"example.com/" + strings.Repeat("a", 64),
	}
	for _, k := range valid {
		if err := validateAnnotationKey(k); err != nil {
			t.Errorf("%q should be valid: %v", k, err)
		}
	}
	for _, k := range invalid {
		if err := validateAnnotationKey(k); err == nil {
			t.Errorf("%q should be invalid", k)
		}
	}
}

func TestValidateImmutableMetadata(t *testing.T) {
	prior := sm("ecosystem", "development", "cloud", "gcp", "region", "us-east1")
	if errs := validateImmutableMetadata(scopeAccount, prior, sm("ecosystem", "development", "cloud", "gcp", "region", "us-west1")); len(errs) != 0 {
		t.Fatalf("region is mutable, got %v", errs)
	}
	errs := validateImmutableMetadata(scopeAccount, prior, sm("ecosystem", "production", "cloud", "aws"))
	if len(errs) != 2 {
		t.Fatalf("expected ecosystem and cloud immutability errors, got %v", errs)
	}
}
