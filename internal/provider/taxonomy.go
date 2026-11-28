// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	scopePlatform    = "platform"
	scopeAccount     = "account"
	scopeEnvironment = "environment"
	scopeService     = "service"
)

var scopes = []string{scopePlatform, scopeAccount, scopeEnvironment, scopeService}

func scopeDepth(scope string) int {
	return slices.Index(scopes, scope)
}

type metadataAttr struct {
	Name      string
	Required  bool
	Values    []string
	Immutable bool
}

var scopeMetadataAttrs = map[string][]metadataAttr{
	scopePlatform: {
		{Name: "organization", Required: true},
		{Name: "status", Required: true, Values: []string{"ACTIVE", "INACTIVE"}},
		{Name: "control_plane", Required: true},
	},
	scopeAccount: {
		{Name: "ecosystem", Required: true, Values: []string{"production", "development"}, Immutable: true},
		{Name: "cloud", Required: true, Values: []string{"gcp", "aws"}, Immutable: true},
		{Name: "region"},
	},
	scopeEnvironment: {
		{Name: "region"},
	},
	scopeService: {
		{Name: "version"},
	},
}

type namePattern struct {
	re          *regexp.Regexp
	maxLen      int
	description string
}

var scopeNamePatterns = map[string]namePattern{
	scopePlatform: {
		re:          regexp.MustCompile(`^[a-z][a-z0-9-]{0,11}$`),
		maxLen:      12,
		description: "1-12 characters, lowercase letters, digits and hyphens, starting with a letter",
	},
	scopeAccount: {
		re:          regexp.MustCompile(`^[a-z]([a-z0-9-]*[a-z0-9])?$`),
		maxLen:      63,
		description: "1-63 characters, lowercase letters, digits and hyphens, starting with a letter and not ending with a hyphen",
	},
	scopeEnvironment: {
		re:          regexp.MustCompile(`^[a-z]([a-z0-9-]{0,16}[a-z0-9])?$`),
		maxLen:      18,
		description: "1-18 characters, lowercase letters, digits and hyphens, starting with a letter and not ending with a hyphen",
	},
	scopeService: {
		re:          regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`),
		maxLen:      40,
		description: "3-40 characters, lowercase letters, digits and hyphens, not starting or ending with a hyphen",
	},
}

var (
	annotationPrefixLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	annotationSegment     = regexp.MustCompile(`^[a-z0-9]([a-z0-9_.-]*[a-z0-9])?$`)
)

func validateName(scope, name string) error {
	p := scopeNamePatterns[scope]
	if len(name) > p.maxLen || !p.re.MatchString(name) {
		return fmt.Errorf("%s name %q is invalid: must be %s", scope, name, p.description)
	}
	return nil
}

func validateMetadata(scope string, m map[string]string) []error {
	var errs []error
	attrs := scopeMetadataAttrs[scope]
	for _, k := range sortedKeys(m) {
		if k == "scope" || k == "platform" {
			errs = append(errs, fmt.Errorf("%s metadata %q is reserved and set by the provider", scope, k))
			continue
		}
		i := slices.IndexFunc(attrs, func(a metadataAttr) bool { return a.Name == k })
		if i < 0 {
			errs = append(errs, fmt.Errorf("%s metadata %q is not allowed; allowed keys are %s", scope, k, attrNames(attrs)))
			continue
		}
		v := m[k]
		if v == "" {
			errs = append(errs, fmt.Errorf("%s metadata %q must not be empty", scope, k))
			continue
		}
		if a := attrs[i]; len(a.Values) > 0 && !slices.Contains(a.Values, v) {
			errs = append(errs, fmt.Errorf("%s metadata %q must be one of %s, got %q", scope, k, quoteJoin(a.Values), v))
		}
	}
	for _, a := range attrs {
		if _, ok := m[a.Name]; a.Required && !ok {
			errs = append(errs, fmt.Errorf("%s metadata %q is required", scope, a.Name))
		}
	}
	return errs
}

func validateImmutableMetadata(scope string, prior, next map[string]string) []error {
	var errs []error
	for _, a := range scopeMetadataAttrs[scope] {
		if !a.Immutable {
			continue
		}
		if p, ok := prior[a.Name]; ok && p != next[a.Name] {
			errs = append(errs, fmt.Errorf("%s metadata %q is immutable: cannot change %q to %q", scope, a.Name, p, next[a.Name]))
		}
	}
	return errs
}

func validateAnnotationKey(key string) error {
	prefix, path, ok := strings.Cut(key, "/")
	invalid := func(reason string) error {
		return fmt.Errorf("annotation key %q is invalid: %s; expected <dns-prefix>/<path>, e.g. cloud.moshlabs.net/gcp/project_id", key, reason)
	}
	if !ok || prefix == "" || path == "" {
		return invalid("missing prefix or path")
	}
	if len(prefix) > 253 {
		return invalid("prefix longer than 253 characters")
	}
	for _, label := range strings.Split(prefix, ".") {
		if len(label) > 63 || !annotationPrefixLabel.MatchString(label) {
			return invalid("prefix must be a lowercase DNS subdomain")
		}
	}
	for _, seg := range strings.Split(path, "/") {
		if len(seg) > 63 || !annotationSegment.MatchString(seg) {
			return invalid(fmt.Sprintf("path segment %q must be 1-63 characters of lowercase letters, digits, '_', '.' or '-', starting and ending alphanumeric", seg))
		}
	}
	return nil
}

func validateAnnotations(m map[string]string) []error {
	var errs []error
	for _, k := range sortedKeys(m) {
		if err := validateAnnotationKey(k); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

func validateEntry(c contextCoords, e contextEntry) []error {
	var errs []error
	for i, name := range c.names() {
		if err := validateName(scopes[i], name); err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, validateMetadata(c.scope(), e.Metadata)...)
	errs = append(errs, validateAnnotations(e.Annotations)...)
	return errs
}

// validateDocument checks every rule in the context taxonomy against the
// whole document, so any write that would leave context.json invalid fails.
func validateDocument(d *contextDocument) error {
	var errs []error
	wrap := func(c contextCoords, es []error) {
		for _, e := range es {
			errs = append(errs, fmt.Errorf("%s: %w", c.id(), e))
		}
	}
	if d.Version != documentVersion {
		errs = append(errs, fmt.Errorf("unsupported context.json version %d, expected %d", d.Version, documentVersion))
	}

	accountOwners := map[string]string{}
	organizations := map[string][]string{}
	controlPlanes := map[string][]string{}

	for _, pName := range sortedKeys(d.Platforms) {
		p := d.Platforms[pName]
		pc := contextCoords{Platform: pName}
		wrap(pc, validateEntry(pc, p.contextEntry))
		if org, ok := p.Metadata["organization"]; ok {
			organizations[org] = append(organizations[org], pName)
		}
		if cp, ok := p.Metadata["control_plane"]; ok {
			controlPlanes[cp] = append(controlPlanes[cp], pName)
		}

		environmentOwners := map[string]string{}
		for _, aName := range sortedKeys(p.Accounts) {
			a := p.Accounts[aName]
			ac := contextCoords{Platform: pName, Account: aName}
			wrap(ac, validateEntry(ac, a.contextEntry))
			if owner, dup := accountOwners[aName]; dup {
				errs = append(errs, fmt.Errorf("%s: account names must be unique across the organization; %q already exists in platform %q", ac.id(), aName, owner))
			} else {
				accountOwners[aName] = pName
			}

			for _, eName := range sortedKeys(a.Environments) {
				e := a.Environments[eName]
				ec := contextCoords{Platform: pName, Account: aName, Environment: eName}
				wrap(ec, validateEntry(ec, e.contextEntry))
				if owner, dup := environmentOwners[eName]; dup {
					errs = append(errs, fmt.Errorf("%s: environment names must be unique within a platform; %q already exists in account %q", ec.id(), eName, owner))
				} else {
					environmentOwners[eName] = aName
				}

				for _, sName := range sortedKeys(e.Services) {
					sc := contextCoords{Platform: pName, Account: aName, Environment: eName, Service: sName}
					wrap(sc, validateEntry(sc, e.Services[sName].contextEntry))
				}
			}
		}
	}

	if len(organizations) > 1 {
		errs = append(errs, fmt.Errorf("all platforms must belong to the same organization; found %s", describeGroups(organizations)))
	}
	if len(controlPlanes) > 1 {
		errs = append(errs, fmt.Errorf("all platforms must name the same control_plane; found %s", describeGroups(controlPlanes)))
	}
	for cp, users := range controlPlanes {
		if _, ok := d.Platforms[cp]; !ok {
			errs = append(errs, fmt.Errorf("control_plane %q named by %s does not exist", cp, quoteJoin(users)))
		}
	}
	return errors.Join(errs...)
}

func attrNames(attrs []metadataAttr) string {
	names := make([]string, len(attrs))
	for i, a := range attrs {
		names[i] = a.Name
	}
	return quoteJoin(names)
}

func quoteJoin(vals []string) string {
	q := make([]string, len(vals))
	for i, v := range vals {
		q[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(q, ", ")
}

func describeGroups(groups map[string][]string) string {
	var parts []string
	for _, k := range sortedKeys(groups) {
		parts = append(parts, fmt.Sprintf("%q (%s)", k, strings.Join(groups[k], ", ")))
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
