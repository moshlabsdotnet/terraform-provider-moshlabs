// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var stringMapType = types.MapType{ElemType: types.StringType}

var contextAttrTypes = map[string]attr.Type{
	"platform":    types.StringType,
	"account":     types.StringType,
	"environment": types.StringType,
	"service":     types.StringType,
	"scope":       types.StringType,
	"metadata":    stringMapType,
	"annotations": stringMapType,
	"labels":      stringMapType,
}

var contextAttrDescriptions = map[string]string{
	"platform":    "Platform name.",
	"account":     "Account name, or null above account scope.",
	"environment": "Environment name, or null above environment scope.",
	"service":     "Service name, or null above service scope.",
	"scope":       "The resolved scope: \"platform\", \"account\", \"environment\", or \"service\".",
	"metadata":    "Metadata cascaded from the platform down to this scope. Every key declared by a resolved scope is present; unset optional keys are null. Includes `platform` and `scope`.",
	"annotations": "Annotations cascaded from the platform down to this scope; a lower scope overrides an inherited key.",
	"labels":      "Cloud-resource-label-safe key/values accumulated across the scope cascade (lowercased, underscores->dashes in keys, dots->dashes in values).",
}

func contextResultValues(ctx context.Context, r contextResult) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	metadata, d := types.MapValueFrom(ctx, types.StringType, stringMapToTF(r.Metadata))
	diags.Append(d...)
	annotations, d := types.MapValueFrom(ctx, types.StringType, r.Annotations)
	diags.Append(d...)
	labels, d := types.MapValueFrom(ctx, types.StringType, r.Labels)
	diags.Append(d...)
	return map[string]attr.Value{
		"platform":    stringPtrToTF(r.Platform),
		"account":     stringPtrToTF(r.Account),
		"environment": stringPtrToTF(r.Environment),
		"service":     stringPtrToTF(r.Service),
		"scope":       types.StringValue(r.Scope),
		"metadata":    metadata,
		"annotations": annotations,
		"labels":      labels,
	}, diags
}

func contextResultObject(ctx context.Context, r contextResult) (types.Object, diag.Diagnostics) {
	vals, diags := contextResultValues(ctx, r)
	if diags.HasError() {
		return types.ObjectNull(contextAttrTypes), diags
	}
	obj, d := types.ObjectValue(contextAttrTypes, vals)
	diags.Append(d...)
	return obj, diags
}

// pendingContextObject is the planned context of a context whose position
// is known but whose resolved values are only known after apply.
func pendingContextObject(c contextCoords) types.Object {
	opt := func(s string) types.String {
		if s == "" {
			return types.StringNull()
		}
		return types.StringValue(s)
	}
	obj, _ := types.ObjectValue(contextAttrTypes, map[string]attr.Value{
		"platform":    types.StringValue(c.Platform),
		"account":     opt(c.Account),
		"environment": opt(c.Environment),
		"service":     opt(c.Service),
		"scope":       types.StringValue(c.scope()),
		"metadata":    types.MapUnknown(types.StringType),
		"annotations": types.MapUnknown(types.StringType),
		"labels":      types.MapUnknown(types.StringType),
	})
	return obj
}

func stringPtrFromTF(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func stringPtrToTF(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// stringMapToTF converts a nil-able string map into framework values, so
// declared-but-unset metadata keys surface as null elements.
func stringMapToTF(m map[string]*string) map[string]types.String {
	out := make(map[string]types.String, len(m))
	for k, v := range m {
		out[k] = stringPtrToTF(v)
	}
	return out
}

// knownStringMap decodes a config map, dropping null elements. ok is false
// when the map or any element is unknown.
func knownStringMap(m types.Map) (map[string]string, bool) {
	if m.IsUnknown() {
		return nil, false
	}
	out := map[string]string{}
	if m.IsNull() {
		return out, true
	}
	for k, v := range m.Elements() {
		s, isString := v.(types.String)
		if !isString || s.IsUnknown() {
			return nil, false
		}
		if !s.IsNull() {
			out[k] = s.ValueString()
		}
	}
	return out, true
}

// nullableStringMap decodes a resolved context's metadata, keeping null
// elements as nil. ok is false when the map or any element is unknown.
func nullableStringMap(m types.Map) (map[string]*string, bool) {
	if m.IsUnknown() {
		return nil, false
	}
	out := map[string]*string{}
	if m.IsNull() {
		return out, true
	}
	for k, v := range m.Elements() {
		s, isString := v.(types.String)
		if !isString || s.IsUnknown() {
			return nil, false
		}
		out[k] = stringPtrFromTF(s)
	}
	return out, true
}

// storedStringMap renders a stored map back into state, keeping the prior
// value's shape (null vs empty, null elements) when the content agrees, so a
// refresh doesn't produce a spurious diff.
func storedStringMap(stored map[string]string, prior types.Map) types.Map {
	elems := map[string]attr.Value{}
	for k, v := range stored {
		elems[k] = types.StringValue(v)
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		for k, v := range prior.Elements() {
			if _, ok := stored[k]; !ok && v.IsNull() {
				elems[k] = types.StringNull()
			}
		}
	}
	if len(elems) == 0 && (prior.IsNull() || prior.IsUnknown()) {
		return types.MapNull(types.StringType)
	}
	return types.MapValueMust(types.StringType, elems)
}
