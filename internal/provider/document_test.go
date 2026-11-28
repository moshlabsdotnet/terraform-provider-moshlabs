// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/moshlabsdotnet/terraform-provider-moshlabs/internal/provider/store"
)

func TestParseContextID(t *testing.T) {
	c, err := parseContextID("core/moshlabs-dev/staging/api")
	if err != nil || c != (contextCoords{"core", "moshlabs-dev", "staging", "api"}) {
		t.Fatalf("parseContextID = %+v, %v", c, err)
	}
	if c.id() != "core/moshlabs-dev/staging/api" || c.scope() != scopeService {
		t.Fatalf("round trip failed: %q %q", c.id(), c.scope())
	}
	for _, bad := range []string{"", "core//staging", "a/b/c/d/e", "core/"} {
		if _, err := parseContextID(bad); err == nil {
			t.Errorf("parseContextID(%q) should fail", bad)
		}
	}
}

func TestSetEntry_ParentMustExist(t *testing.T) {
	d := validDocument()
	err := d.setEntry(contextCoords{Platform: "core", Account: "nope", Environment: "prod"}, contextEntry{})
	if err == nil || !strings.Contains(err.Error(), `parent account "core/nope" does not exist`) {
		t.Fatalf("expected A5 parent error, got %v", err)
	}
	if err := d.setEntry(contextCoords{Platform: "new"}, contextEntry{}); err != nil {
		t.Fatalf("a platform has no parent, got %v", err)
	}
}

func TestRemoveEntry_ChildrenBlockDelete(t *testing.T) {
	d := validDocument()
	err := d.removeEntry(contextCoords{Platform: "core", Account: "moshlabs-dev"})
	if err == nil || !strings.Contains(err.Error(), "core/moshlabs-dev/staging") {
		t.Fatalf("expected A6 children error, got %v", err)
	}
	svc := contextCoords{Platform: "core", Account: "moshlabs-dev", Environment: "staging", Service: "api"}
	if err := d.removeEntry(svc); err != nil {
		t.Fatalf("leaf delete failed: %v", err)
	}
	if d.entry(svc) != nil {
		t.Fatal("service still present after delete")
	}
	if err := d.removeEntry(svc); err != nil {
		t.Fatalf("deleting a missing entry should be a no-op, got %v", err)
	}
}

func TestDocumentRoundTrip(t *testing.T) {
	d := validDocument()
	data, err := encodeContextDocument(d)
	if err != nil {
		t.Fatal(err)
	}
	back, err := decodeContextDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := encodeContextDocument(back)
	if string(again) != string(data) {
		t.Fatalf("round trip changed the document:\n%s\n---\n%s", data, again)
	}
	if !strings.Contains(string(data), `"annotations": {}`) {
		t.Fatalf("empty maps should encode as {}:\n%s", data)
	}
	if _, err := decodeContextDocument([]byte(`{"version":1,"platforms":{},"extra":true}`)); err == nil {
		t.Fatal("unknown fields should be rejected")
	}
}

func TestMutate_CreatesDocumentAndIncrementsSerial(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	platform := contextCoords{Platform: "core"}
	add := func(d *contextDocument) error {
		return d.setEntry(platform, contextEntry{Metadata: sm("organization", "o", "status", "ACTIVE", "control_plane", "core")})
	}
	d, err := mutateContextDocument(ctx, st, add)
	if err != nil {
		t.Fatal(err)
	}
	if d.Serial != 1 {
		t.Fatalf("serial = %d, want 1", d.Serial)
	}
	d, err = mutateContextDocument(ctx, st, add)
	if err != nil || d.Serial != 2 {
		t.Fatalf("serial = %d, err = %v, want 2", d.Serial, err)
	}
}

func TestMutate_RejectsInvalidResult(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	_, err := mutateContextDocument(ctx, st, func(d *contextDocument) error {
		return d.setEntry(contextCoords{Platform: "core"}, contextEntry{Metadata: sm("status", "ACTIVE")})
	})
	if err == nil || !strings.Contains(err.Error(), "would be invalid") {
		t.Fatalf("expected validation failure, got %v", err)
	}
	if data, _, _ := st.Get(ctx); data != nil {
		t.Fatal("nothing should have been written")
	}
}

func TestMutate_RetriesOnConcurrentWrite(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	seed, _ := encodeContextDocument(validDocument())
	st.Set(seed)

	st.BeforePut = func(m *store.Memory) {
		d := validDocument()
		_ = d.setEntry(contextCoords{Platform: "core", Account: "moshlabs-dev", Environment: "qa"}, contextEntry{})
		d.Serial = 7
		data, _ := encodeContextDocument(d)
		m.Set(data)
	}
	calls := 0
	d, err := mutateContextDocument(ctx, st, func(d *contextDocument) error {
		calls++
		return d.setEntry(contextCoords{Platform: "core", Account: "moshlabs", Environment: "prod"}, contextEntry{})
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("fn ran %d times, want 2 (one retry)", calls)
	}
	if d.entry(contextCoords{Platform: "core", Account: "moshlabs-dev", Environment: "qa"}) == nil {
		t.Fatal("the concurrent writer's change was lost")
	}
	if d.Serial != 8 {
		t.Fatalf("serial = %d, want 8", d.Serial)
	}
}

type failingStore struct{ store.Memory }

func (f *failingStore) Put(context.Context, []byte, string) error { return store.ErrPreconditionFailed }

func TestMutate_GivesUpAfterMaxAttempts(t *testing.T) {
	st := &failingStore{}
	_, err := mutateContextDocument(context.Background(), st, func(d *contextDocument) error {
		return d.setEntry(contextCoords{Platform: "core"}, contextEntry{Metadata: sm("organization", "o", "status", "ACTIVE", "control_plane", "core")})
	})
	if !errors.Is(err, store.ErrPreconditionFailed) {
		t.Fatalf("expected precondition failure after retries, got %v", err)
	}
}

func TestLookupContext(t *testing.T) {
	d := validDocument()
	tests := []struct {
		name      string
		c         contextCoords
		scope     string
		wantScope string
		wantID    string
		wantErr   string
	}{
		{"platform", contextCoords{Platform: "core"}, "", "platform", "core", ""},
		{"environment without account", contextCoords{Platform: "core", Environment: "staging"}, "", "environment", "core/moshlabs-dev/staging", ""},
		{"environment narrowed to account", contextCoords{Platform: "core", Environment: "staging"}, "account", "account", "core/moshlabs-dev", ""},
		{"service narrowed to platform", contextCoords{Platform: "core", Environment: "staging", Service: "api"}, "platform", "platform", "core", ""},
		{"scope deeper than coordinates", contextCoords{Platform: "core", Account: "moshlabs"}, "environment", "", "", `scope "environment" is deeper`},
		{"invalid scope", contextCoords{Platform: "core"}, "org", "", "", "scope must be one of"},
		{"service without environment", contextCoords{Platform: "core", Account: "moshlabs-dev", Service: "api"}, "", "", "", "requires an environment"},
		{"missing environment", contextCoords{Platform: "core", Environment: "prod"}, "", "", "", `environment "prod" not found in platform "core"`},
		{"missing deeper entry still errors when narrowed", contextCoords{Platform: "core", Account: "moshlabs", Environment: "staging"}, "account", "", "", "not found"},
		{"other platform", contextCoords{Platform: "spoke"}, "", "platform", "spoke", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := lookupContext(d, tt.c, tt.scope)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			id := contextCoords{
				Platform:    derefPtr(got.Platform),
				Account:     strings.TrimPrefix(derefPtr(got.Account), "<nil>"),
				Environment: strings.TrimPrefix(derefPtr(got.Environment), "<nil>"),
				Service:     strings.TrimPrefix(derefPtr(got.Service), "<nil>"),
			}.id()
			if got.Scope != tt.wantScope || id != tt.wantID {
				t.Fatalf("got scope %q id %q, want %q %q", got.Scope, id, tt.wantScope, tt.wantID)
			}
		})
	}
}
