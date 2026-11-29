// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"fmt"
	"strings"
)

// contextResult is the resolved context. Metadata values are *string because
// every declared key of every resolved scope is present, unset optional keys
// as explicit nulls, so consumers can index them directly
// (`context.metadata.cloud`).
type contextResult struct {
	Scope       string
	Platform    *string
	Account     *string
	Environment *string
	Service     *string
	Metadata    map[string]*string
	Annotations map[string]string
	Labels      map[string]string
}

// resolve walks the stored tree from the platform down to c, resolving each
// scope on top of the one above it.
func (d *contextDocument) resolve(c contextCoords) (contextResult, error) {
	names := c.names()
	if len(names) == 0 {
		return contextResult{}, fmt.Errorf("platform must be set")
	}

	var parent *contextResult
	for depth := range names {
		at := c.truncate(scopes[depth])
		e := d.entry(at)
		if e == nil {
			return contextResult{}, fmt.Errorf("%s %q not found in context.json", scopes[depth], at.id())
		}
		result := resolveScope(parent, at, *e)
		parent = &result
	}
	return *parent, nil
}

// resolveScope resolves the context at c from its parent's resolved context
// (nil at platform scope) and c's own entry: metadata and annotations cascade
// over the parent's, and labels accumulate on top of the parent's. It needs
// nothing but those two inputs, so a context can be resolved at plan time
// from a parent context passed through the configuration.
func resolveScope(parent *contextResult, c contextCoords, e contextEntry) contextResult {
	var result contextResult
	if parent != nil {
		result = *parent
	}
	scope := c.scope()

	own := map[string]*string{}
	for _, a := range scopeMetadataAttrs[scope] {
		if v, ok := e.Metadata[a.Name]; ok {
			own[a.Name] = strptr(v)
		} else {
			own[a.Name] = nil
		}
	}
	metadata := overlayMetadata(result.Metadata, own)
	metadata["scope"] = strptr(scope)

	annotations := map[string]string{}
	for k, v := range result.Annotations {
		annotations[k] = v
	}
	for k, v := range e.Annotations {
		annotations[k] = v
	}

	labels := map[string]string{}
	platform := strptr(c.Platform)
	var layer map[string]*string
	switch scope {
	case scopePlatform:
		metadata["platform"] = platform
		layer = mergeMetadata(
			map[string]*string{"platform": platform},
			filterKeys(metadata, "scope"),
			map[string]*string{"terraform": strptr("true")},
		)
		result.Platform = platform
	case scopeAccount:
		layer = mergeMetadata(
			map[string]*string{"platform": platform, "account": strptr(c.Account)},
			filterKeys(metadata, "scope", "platform", "ecosystem"),
		)
		result.Account = strptr(c.Account)
	case scopeEnvironment:
		layer = mergeMetadata(
			map[string]*string{"platform": platform, "account": strptr(c.Account), "environment": strptr(c.Environment)},
			filterKeys(metadata, "scope"),
		)
		result.Environment = strptr(c.Environment)
	case scopeService:
		layer = mergeMetadata(
			map[string]*string{"platform": platform, "account": strptr(c.Account), "environment": strptr(c.Environment), "service": strptr(c.Service)},
			filterKeys(metadata, "scope"),
			map[string]*string{"env": strptr(c.Environment)},
		)
		result.Service = strptr(c.Service)
	}
	if scope != scopePlatform {
		for k, v := range result.Labels {
			labels[k] = v
		}
	}
	for k, v := range normalizeLabels(layer) {
		labels[k] = v
	}

	result.Scope = scope
	result.Metadata = metadata
	result.Annotations = annotations
	result.Labels = labels
	return result
}

// coords is the position of a resolved context.
func (r contextResult) coords() contextCoords {
	return contextCoords{
		Platform:    derefString(r.Platform),
		Account:     derefString(r.Account),
		Environment: derefString(r.Environment),
		Service:     derefString(r.Service),
	}
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func strptr(s string) *string { return &s }

// overlayMetadata layers own over base. A null in own only fills a key base
// doesn't already have, so an unset environment region keeps the account's.
func overlayMetadata(base, own map[string]*string) map[string]*string {
	out := mergeMetadata(base)
	for k, v := range own {
		if _, exists := out[k]; v != nil || !exists {
			out[k] = v
		}
	}
	return out
}

// mergeMetadata merges maps left-to-right, later maps overriding earlier
// ones on key collision, including with an explicit null. nil maps are
// skipped.
func mergeMetadata(maps ...map[string]*string) map[string]*string {
	out := map[string]*string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func filterKeys(m map[string]*string, allowed ...string) map[string]*string {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, k := range allowed {
		allowedSet[k] = struct{}{}
	}
	out := map[string]*string{}
	for k, v := range m {
		if _, ok := allowedSet[k]; ok {
			out[k] = v
		}
	}
	return out
}

// normalizeLabels lowercases keys/values and swaps the separators that are
// invalid in cloud label keys/values (underscores in keys, dots in values),
// dropping null values.
func normalizeLabels(labels map[string]*string) map[string]string {
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		if v == nil {
			continue
		}
		key := strings.ToLower(strings.ReplaceAll(k, "_", "-"))
		val := strings.ToLower(strings.ReplaceAll(*v, ".", "-"))
		out[key] = val
	}
	return out
}
