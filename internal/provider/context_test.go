// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

const nullv = "\x00null"

func md(kv ...string) map[string]*string {
	out := map[string]*string{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == nullv {
			out[kv[i]] = nil
		} else {
			out[kv[i]] = strptr(kv[i+1])
		}
	}
	return out
}

func sm(kv ...string) map[string]string {
	out := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func derefPtr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func derefMap(m map[string]*string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = derefPtr(v)
	}
	return out
}

func samePtr(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func TestMergeMetadata(t *testing.T) {
	tests := []struct {
		name string
		in   []map[string]*string
		want map[string]string
	}{
		{"no maps", nil, map[string]string{}},
		{"nil maps are skipped", []map[string]*string{md("a", "1"), nil, md("b", "2")}, map[string]string{"a": "1", "b": "2"}},
		{"later map overrides earlier", []map[string]*string{md("a", "1"), md("a", "2")}, map[string]string{"a": "2"}},
		{"explicit null overrides a value", []map[string]*string{md("a", "1"), md("a", nullv)}, map[string]string{"a": "<nil>"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := derefMap(mergeMetadata(tt.in...)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("mergeMetadata = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestOverlayMetadata(t *testing.T) {
	got := derefMap(overlayMetadata(md("region", "r1", "a", "1"), md("region", nullv, "a", "2", "b", nullv)))
	want := map[string]string{"region": "r1", "a": "2", "b": "<nil>"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("overlayMetadata = %#v, want %#v", got, want)
	}
}

func TestFilterKeys(t *testing.T) {
	got := derefMap(filterKeys(md("a", "1", "b", nullv, "c", "3", "Scope", "x"), "b", "c", "scope"))
	want := map[string]string{"b": "<nil>", "c": "3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filterKeys = %#v, want %#v", got, want)
	}
}

func TestNormalizeLabels(t *testing.T) {
	got := normalizeLabels(md(
		"environment_id", "42",
		"Platform", "Some.Dotted_Value",
		"a.b", "x_y",
		"dropped", nullv,
		"empty", "",
	))
	want := map[string]string{
		"environment-id": "42",
		"platform":       "some-dotted_value",
		"a.b":            "x_y",
		"empty":          "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalizeLabels = %#v, want %#v", got, want)
	}
}

type wantContext struct {
	scope       string
	platform    *string
	account     *string
	environment *string
	service     *string
	metadata    map[string]string
	annotations map[string]string
	labels      map[string]string
}

func checkContext(t *testing.T, got contextResult, want wantContext) {
	t.Helper()
	if got.Scope != want.scope {
		t.Errorf("Scope = %q, want %q", got.Scope, want.scope)
	}
	for _, f := range []struct {
		name      string
		got, want *string
	}{
		{"Platform", got.Platform, want.platform},
		{"Account", got.Account, want.account},
		{"Environment", got.Environment, want.environment},
		{"Service", got.Service, want.service},
	} {
		if !samePtr(f.got, f.want) {
			t.Errorf("%s = %s, want %s", f.name, derefPtr(f.got), derefPtr(f.want))
		}
	}
	if m := derefMap(got.Metadata); !reflect.DeepEqual(m, want.metadata) {
		t.Errorf("Metadata = %#v\n want %#v", m, want.metadata)
	}
	wantAnnotations := want.annotations
	if wantAnnotations == nil {
		wantAnnotations = map[string]string{}
	}
	if !reflect.DeepEqual(got.Annotations, wantAnnotations) {
		t.Errorf("Annotations = %#v\n want %#v", got.Annotations, wantAnnotations)
	}
	if !reflect.DeepEqual(got.Labels, want.labels) {
		t.Errorf("Labels = %#v\n want %#v", got.Labels, want.labels)
	}
}

// cascadeDocument holds the same contexts as the v1 cascade parity fixture.
// Names deliberately break the naming rules: resolve doesn't validate, and
// keeping them proves labels normalize exactly as before.
func cascadeDocument() *contextDocument {
	d := newContextDocument()
	must := func(c contextCoords, e contextEntry) {
		if err := d.setEntry(c, e); err != nil {
			panic(err)
		}
	}
	must(contextCoords{Platform: "Acme_Plat"}, contextEntry{
		Metadata:    sm("organization", "Acme.com", "status", "ACTIVE", "control_plane", "core"),
		Annotations: sm("example.com/owner", "platform-team"),
	})
	must(contextCoords{Platform: "Acme_Plat", Account: "Acct.One"}, contextEntry{
		Metadata:    sm("ecosystem", "development", "cloud", "gcp"),
		Annotations: sm("cloud.moshlabs.net/gcp/project_id", "acct-one-x1y2"),
	})
	must(contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "dev"}, contextEntry{
		Metadata:    sm("region", "us-east1"),
		Annotations: sm("example.com/owner", "dev-team"),
	})
	must(contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "dev", Service: "api_svc"}, contextEntry{
		Metadata: sm("version", "1.2.3"),
	})
	return d
}

func TestResolve_Cascade(t *testing.T) {
	d := cascadeDocument()
	p := contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "dev", Service: "api_svc"}

	tests := []struct {
		scope string
		want  wantContext
	}{
		{scopePlatform, wantContext{
			scope:       "platform",
			platform:    strptr("Acme_Plat"),
			metadata:    map[string]string{"control_plane": "core", "organization": "Acme.com", "platform": "Acme_Plat", "scope": "platform", "status": "ACTIVE"},
			annotations: sm("example.com/owner", "platform-team"),
			labels:      map[string]string{"platform": "acme_plat", "scope": "platform", "terraform": "true"},
		}},
		{scopeAccount, wantContext{
			scope:       "account",
			platform:    strptr("Acme_Plat"),
			account:     strptr("Acct.One"),
			metadata:    map[string]string{"cloud": "gcp", "control_plane": "core", "ecosystem": "development", "organization": "Acme.com", "platform": "Acme_Plat", "region": "<nil>", "scope": "account", "status": "ACTIVE"},
			annotations: sm("example.com/owner", "platform-team", "cloud.moshlabs.net/gcp/project_id", "acct-one-x1y2"),
			labels:      map[string]string{"account": "acct-one", "ecosystem": "development", "platform": "acme_plat", "scope": "account", "terraform": "true"},
		}},
		{scopeEnvironment, wantContext{
			scope:       "environment",
			platform:    strptr("Acme_Plat"),
			account:     strptr("Acct.One"),
			environment: strptr("dev"),
			metadata:    map[string]string{"cloud": "gcp", "control_plane": "core", "ecosystem": "development", "organization": "Acme.com", "platform": "Acme_Plat", "region": "us-east1", "scope": "environment", "status": "ACTIVE"},
			annotations: sm("example.com/owner", "dev-team", "cloud.moshlabs.net/gcp/project_id", "acct-one-x1y2"),
			labels:      map[string]string{"account": "acct-one", "ecosystem": "development", "environment": "dev", "platform": "acme_plat", "scope": "environment", "terraform": "true"},
		}},
		{scopeService, wantContext{
			scope:       "service",
			platform:    strptr("Acme_Plat"),
			account:     strptr("Acct.One"),
			environment: strptr("dev"),
			service:     strptr("api_svc"),
			metadata:    map[string]string{"cloud": "gcp", "control_plane": "core", "ecosystem": "development", "organization": "Acme.com", "platform": "Acme_Plat", "region": "us-east1", "scope": "service", "status": "ACTIVE", "version": "1.2.3"},
			annotations: sm("example.com/owner", "dev-team", "cloud.moshlabs.net/gcp/project_id", "acct-one-x1y2"),
			labels:      map[string]string{"account": "acct-one", "ecosystem": "development", "env": "dev", "environment": "dev", "platform": "acme_plat", "scope": "service", "service": "api_svc", "terraform": "true"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.scope, func(t *testing.T) {
			got, err := d.resolve(p.truncate(tt.scope))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkContext(t, got, tt.want)
		})
	}
}

func TestResolve_EnvironmentRegionOverridesAccount(t *testing.T) {
	d := cascadeDocument()
	d.Platforms["Acme_Plat"].Accounts["Acct.One"].Metadata["region"] = "us-west1"

	acct, _ := d.resolve(contextCoords{Platform: "Acme_Plat", Account: "Acct.One"})
	if got := derefPtr(acct.Metadata["region"]); got != "us-west1" {
		t.Fatalf("account region = %s, want us-west1", got)
	}
	env, _ := d.resolve(contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "dev"})
	if got := derefPtr(env.Metadata["region"]); got != "us-east1" {
		t.Fatalf("environment region = %s, want us-east1", got)
	}

	delete(d.Platforms["Acme_Plat"].Accounts["Acct.One"].Environments["dev"].Metadata, "region")
	env, _ = d.resolve(contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "dev"})
	if got := derefPtr(env.Metadata["region"]); got != "us-west1" {
		t.Fatalf("unset environment region = %s, want inherited us-west1", got)
	}
}

func TestResolveScope_FromParentContextObject(t *testing.T) {
	d := cascadeDocument()
	p := contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "dev", Service: "api_svc"}

	for _, scope := range []string{scopeAccount, scopeEnvironment, scopeService} {
		t.Run(scope, func(t *testing.T) {
			c := p.truncate(scope)
			parent, err := d.resolve(c.truncate(scopes[len(c.names())-2]))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			obj, diags := contextResultObject(context.Background(), parent)
			if diags.HasError() {
				t.Fatalf("contextResultObject: %v", diags)
			}
			fromInit, full, known := contextResourceModel{Init: obj}.initContext()
			if !full || !known {
				t.Fatalf("initContext full=%v known=%v, want both true", full, known)
			}

			got := resolveScope(&fromInit, c, *d.entry(c))
			want, err := d.resolve(c)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("resolveScope from init = %+v\n want %+v", got, want)
			}
		})
	}
}

func TestResolve_MissingEntry(t *testing.T) {
	d := cascadeDocument()
	_, err := d.resolve(contextCoords{Platform: "Acme_Plat", Account: "Acct.One", Environment: "nope"})
	if err == nil || !strings.Contains(err.Error(), `environment "Acme_Plat/Acct.One/nope" not found`) {
		t.Fatalf("expected not-found error, got %v", err)
	}
}
