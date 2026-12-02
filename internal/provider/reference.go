// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"fmt"
	"regexp"
	"strings"
)

var referenceNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// reference is a parsed `[platform:][path][#name]` string.
type reference struct {
	Platform string
	Absolute bool
	Child    bool
	Ups      int
	Segments []string
	Name     string
}

func parseReference(s string) (reference, error) {
	var r reference
	invalid := func(format string, args ...any) (reference, error) {
		return reference{}, fmt.Errorf("invalid reference %q: %s", s, fmt.Sprintf(format, args...))
	}

	rest := s
	if i := strings.Index(rest, "#"); i >= 0 {
		r.Name = rest[i+1:]
		rest = rest[:i]
		if !referenceNamePattern.MatchString(r.Name) {
			return invalid("name %q must be 1-63 lowercase letters, digits and hyphens, not starting or ending with a hyphen", r.Name)
		}
	}

	if i := strings.Index(rest, ":"); i >= 0 {
		r.Platform = rest[:i]
		rest = rest[i+1:]
		if err := validateName(scopePlatform, r.Platform); err != nil {
			return invalid("%s", err)
		}
	}
	if strings.ContainsAny(rest, ":#") {
		return invalid("expected [platform:][path][#name]")
	}

	if rest == "" {
		return r, nil
	}
	if strings.HasPrefix(rest, "/") {
		r.Absolute = true
		rest = rest[1:]
		if rest == "" {
			return r, nil
		}
	}

	for i, seg := range strings.Split(rest, "/") {
		switch {
		case seg == "":
			return invalid("empty path segment")
		case seg == "..":
			if r.Absolute {
				return invalid("\"..\" is not allowed in an absolute path")
			}
			if r.Child || len(r.Segments) > 0 {
				return invalid("\"..\" may only lead a relative path")
			}
			r.Ups++
		case seg == ".":
			if r.Absolute || i > 0 {
				return invalid("\".\" may only lead a relative path, as \"./child\"")
			}
			r.Child = true
		default:
			r.Segments = append(r.Segments, seg)
		}
	}
	if r.Child && len(r.Segments) == 0 {
		return invalid("\"./\" must be followed by a child; an empty path is the current context")
	}
	if len(r.Segments) > len(scopes)-1 {
		return invalid("too many path segments")
	}
	return r, nil
}

// canonical is the reference's identity: two references name the same
// resource if and only if their canonical strings are equal.
func canonicalReference(c contextCoords, name string) string {
	if name == "" {
		return c.id()
	}
	return c.id() + "#" + name
}

// resolveReference resolves r relative to from. from must have a platform.
func (d *contextDocument) resolveReference(from contextCoords, r reference) (contextCoords, error) {
	if from.Platform == "" {
		return contextCoords{}, fmt.Errorf("the context to resolve from has no platform")
	}
	var base contextCoords
	segments := r.Segments
	switch {
	case r.Absolute:
		platform := r.Platform
		if platform == "" {
			platform = from.Platform
		}
		if len(r.Segments) > 0 {
			owner, err := d.findAccountPlatform(r.Segments[0])
			if err != nil {
				return contextCoords{}, err
			}
			if r.Platform != "" && owner != r.Platform {
				return contextCoords{}, fmt.Errorf("account %q belongs to platform %q, not %q", r.Segments[0], owner, r.Platform)
			}
			platform = owner
		}
		base = contextCoords{Platform: platform}
	default:
		depth := len(from.names()) - 1
		ups := r.Ups
		sibling := !r.Child && r.Ups == 0 && len(r.Segments) > 0
		if sibling {
			if depth == 0 {
				return contextCoords{}, fmt.Errorf("platforms have no siblings; use %q to reach another platform", r.Segments[0]+":")
			}
			ups = 1
		}
		if ups > depth {
			return contextCoords{}, fmt.Errorf("%q climbs above the platform from %s", strings.Repeat("../", ups), from.id())
		}
		if over := depth - ups + len(r.Segments) - (len(scopes) - 1); over > 0 {
			return contextCoords{}, fmt.Errorf("%q would be below service scope; services have no children", r.Segments[len(r.Segments)-over])
		}
		keep := scopes[depth-ups]
		platformWide := sibling && scopes[depth] != scopeService
		if platformWide {
			keep = scopePlatform
		}
		if r.Platform == "" || r.Platform == from.Platform {
			base = from.truncate(keep)
		} else {
			inferred, err := d.inferPlatform(from, r.Platform, keep)
			if err != nil {
				return contextCoords{}, err
			}
			base = inferred
		}
		if platformWide {
			found, err := d.findInPlatform(base.Platform, scopes[depth], segments[0])
			if err != nil {
				return contextCoords{}, err
			}
			base = found
			segments = segments[1:]
		}
	}

	out := base
	fields := []*string{&out.Account, &out.Environment, &out.Service}
	for _, seg := range segments {
		depth := len(out.names())
		if err := validateName(scopes[depth], seg); err != nil {
			return contextCoords{}, err
		}
		*fields[depth-1] = seg
	}

	if _, err := d.resolve(out); err != nil {
		return contextCoords{}, err
	}
	return out, nil
}

// findInPlatform locates an account or environment by name anywhere in
// platform; both are unique there.
func (d *contextDocument) findInPlatform(platform, scope, name string) (contextCoords, error) {
	if err := validateName(scope, name); err != nil {
		return contextCoords{}, err
	}
	p := d.Platforms[platform]
	if p == nil {
		return contextCoords{}, fmt.Errorf("platform %q not found in context.json", platform)
	}
	switch scope {
	case scopeAccount:
		if p.Accounts[name] == nil {
			return contextCoords{}, fmt.Errorf("account %q not found in platform %q", name, platform)
		}
		return contextCoords{Platform: platform, Account: name}, nil
	default:
		account, err := d.findEnvironmentAccount(platform, name)
		if err != nil {
			return contextCoords{}, err
		}
		return contextCoords{Platform: platform, Account: account, Environment: name}, nil
	}
}

func (d *contextDocument) findAccountPlatform(account string) (string, error) {
	var found []string
	for _, pName := range sortedKeys(d.Platforms) {
		if _, ok := d.Platforms[pName].Accounts[account]; ok {
			found = append(found, pName)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("account %q not found in context.json", account)
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("account %q exists in more than one platform (%s); context.json is invalid", account, quoteJoin(found))
	}
}

// inferPlatform finds platform's equivalent of from, down to scope keep:
// the account with from's ecosystem, then the environment with from's
// environment name (else the account's only environment), then the service
// with from's name. Anything but exactly one match is an error.
func (d *contextDocument) inferPlatform(from contextCoords, platform, keep string) (contextCoords, error) {
	p := d.Platforms[platform]
	if p == nil {
		return contextCoords{}, fmt.Errorf("platform %q not found in context.json", platform)
	}
	out := contextCoords{Platform: platform}
	if scopeDepth(keep) < scopeDepth(scopeAccount) {
		return out, nil
	}
	explicit := fmt.Sprintf("write the path absolute instead (%s:/<account>/...)", platform)

	fromAccount := d.entry(from.truncate(scopeAccount))
	if fromAccount == nil {
		return contextCoords{}, fmt.Errorf("account %q not found in context.json", from.truncate(scopeAccount).id())
	}
	ecosystem := fromAccount.Metadata["ecosystem"]
	var accounts []string
	for _, aName := range sortedKeys(p.Accounts) {
		if p.Accounts[aName].Metadata["ecosystem"] == ecosystem {
			accounts = append(accounts, aName)
		}
	}
	if len(accounts) != 1 {
		return contextCoords{}, fmt.Errorf("platform %q has %d accounts with ecosystem %q (%s); %s", platform, len(accounts), ecosystem, quoteJoin(accounts), explicit)
	}
	out.Account = accounts[0]
	if scopeDepth(keep) < scopeDepth(scopeEnvironment) {
		return out, nil
	}

	envs := p.Accounts[out.Account].Environments
	switch {
	case envs[from.Environment] != nil:
		out.Environment = from.Environment
	case len(envs) == 1:
		out.Environment = sortedKeys(envs)[0]
	default:
		return contextCoords{}, fmt.Errorf("account %q has no environment %q and %d others (%s); %s", out.id(), from.Environment, len(envs), quoteJoin(sortedKeys(envs)), explicit)
	}
	if scopeDepth(keep) < scopeDepth(scopeService) {
		return out, nil
	}

	if envs[out.Environment].Services[from.Service] == nil {
		return contextCoords{}, fmt.Errorf("environment %q has no service %q; %s", out.id(), from.Service, explicit)
	}
	out.Service = from.Service
	return out, nil
}
