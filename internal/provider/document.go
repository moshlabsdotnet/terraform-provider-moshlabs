// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/moshlabsdotnet/terraform-provider-moshlabs/internal/provider/store"
)

const (
	documentVersion  = 1
	maxWriteAttempts = 5
)

type contextCoords struct {
	Platform    string
	Account     string
	Environment string
	Service     string
}

func (c contextCoords) names() []string {
	all := []string{c.Platform, c.Account, c.Environment, c.Service}
	for i, n := range all {
		if n == "" {
			return all[:i]
		}
	}
	return all
}

func (c contextCoords) scope() string {
	return scopes[len(c.names())-1]
}

func (c contextCoords) id() string {
	return strings.Join(c.names(), "/")
}

func (c contextCoords) truncate(scope string) contextCoords {
	out := c
	switch scope {
	case scopePlatform:
		out.Account, out.Environment, out.Service = "", "", ""
	case scopeAccount:
		out.Environment, out.Service = "", ""
	case scopeEnvironment:
		out.Service = ""
	}
	return out
}

func parseContextID(id string) (contextCoords, error) {
	parts := strings.Split(id, "/")
	if len(parts) > len(scopes) || slices.Contains(parts, "") {
		return contextCoords{}, fmt.Errorf("invalid context id %q: expected platform[/account[/environment[/service]]]", id)
	}
	var c contextCoords
	fields := []*string{&c.Platform, &c.Account, &c.Environment, &c.Service}
	for i, p := range parts {
		*fields[i] = p
	}
	return c, nil
}

type contextEntry struct {
	Metadata    map[string]string `json:"metadata"`
	Annotations map[string]string `json:"annotations"`
}

type serviceEntry struct {
	contextEntry
}

type environmentEntry struct {
	contextEntry
	Services map[string]*serviceEntry `json:"services"`
}

type accountEntry struct {
	contextEntry
	Environments map[string]*environmentEntry `json:"environments"`
}

type platformEntry struct {
	contextEntry
	Accounts map[string]*accountEntry `json:"accounts"`
}

type contextDocument struct {
	Version   int                       `json:"version"`
	Serial    int64                     `json:"serial"`
	Platforms map[string]*platformEntry `json:"platforms"`
}

func newContextDocument() *contextDocument {
	return &contextDocument{Version: documentVersion, Platforms: map[string]*platformEntry{}}
}

func (d *contextDocument) entry(c contextCoords) *contextEntry {
	p := d.Platforms[c.Platform]
	if p == nil {
		return nil
	}
	if c.Account == "" {
		return &p.contextEntry
	}
	a := p.Accounts[c.Account]
	if a == nil {
		return nil
	}
	if c.Environment == "" {
		return &a.contextEntry
	}
	e := a.Environments[c.Environment]
	if e == nil {
		return nil
	}
	if c.Service == "" {
		return &e.contextEntry
	}
	s := e.Services[c.Service]
	if s == nil {
		return nil
	}
	return &s.contextEntry
}

func (d *contextDocument) children(c contextCoords) []string {
	var names []string
	switch c.scope() {
	case scopePlatform:
		if p := d.Platforms[c.Platform]; p != nil {
			names = sortedKeys(p.Accounts)
		}
	case scopeAccount:
		if a := d.Platforms[c.Platform].Accounts[c.Account]; a != nil {
			names = sortedKeys(a.Environments)
		}
	case scopeEnvironment:
		if e := d.Platforms[c.Platform].Accounts[c.Account].Environments[c.Environment]; e != nil {
			names = sortedKeys(e.Services)
		}
	}
	ids := make([]string, len(names))
	for i, n := range names {
		ids[i] = c.id() + "/" + n
	}
	return ids
}

// setEntry creates or replaces the entry at c. The parent must already exist.
func (d *contextDocument) setEntry(c contextCoords, e contextEntry) error {
	e = normalizeEntry(e)
	if c.Account != "" {
		parent := c.truncate(scopes[len(c.names())-2])
		if d.entry(parent) == nil {
			return fmt.Errorf("cannot create %s %q: parent %s %q does not exist", c.scope(), c.id(), parent.scope(), parent.id())
		}
	}
	switch c.scope() {
	case scopePlatform:
		if p := d.Platforms[c.Platform]; p != nil {
			p.contextEntry = e
		} else {
			d.Platforms[c.Platform] = &platformEntry{contextEntry: e, Accounts: map[string]*accountEntry{}}
		}
	case scopeAccount:
		accounts := d.Platforms[c.Platform].Accounts
		if a := accounts[c.Account]; a != nil {
			a.contextEntry = e
		} else {
			accounts[c.Account] = &accountEntry{contextEntry: e, Environments: map[string]*environmentEntry{}}
		}
	case scopeEnvironment:
		envs := d.Platforms[c.Platform].Accounts[c.Account].Environments
		if en := envs[c.Environment]; en != nil {
			en.contextEntry = e
		} else {
			envs[c.Environment] = &environmentEntry{contextEntry: e, Services: map[string]*serviceEntry{}}
		}
	case scopeService:
		d.Platforms[c.Platform].Accounts[c.Account].Environments[c.Environment].Services[c.Service] = &serviceEntry{contextEntry: e}
	}
	return nil
}

// removeEntry deletes the entry at c. Contexts with children cannot be deleted.
func (d *contextDocument) removeEntry(c contextCoords) error {
	if d.entry(c) == nil {
		return nil
	}
	if kids := d.children(c); len(kids) > 0 {
		return fmt.Errorf("cannot delete %s %q: it still has children: %s", c.scope(), c.id(), strings.Join(kids, ", "))
	}
	switch c.scope() {
	case scopePlatform:
		delete(d.Platforms, c.Platform)
	case scopeAccount:
		delete(d.Platforms[c.Platform].Accounts, c.Account)
	case scopeEnvironment:
		delete(d.Platforms[c.Platform].Accounts[c.Account].Environments, c.Environment)
	case scopeService:
		delete(d.Platforms[c.Platform].Accounts[c.Account].Environments[c.Environment].Services, c.Service)
	}
	return nil
}

// findEnvironmentAccount returns the account holding an environment, relying
// on environment names being unique within a platform.
func (d *contextDocument) findEnvironmentAccount(platform, environment string) (string, error) {
	p := d.Platforms[platform]
	if p == nil {
		return "", fmt.Errorf("platform %q not found in context.json", platform)
	}
	var found []string
	for _, aName := range sortedKeys(p.Accounts) {
		if _, ok := p.Accounts[aName].Environments[environment]; ok {
			found = append(found, aName)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("environment %q not found in platform %q", environment, platform)
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("environment %q exists in more than one account of platform %q (%s); set account explicitly", environment, platform, strings.Join(found, ", "))
	}
}

func normalizeEntry(e contextEntry) contextEntry {
	if e.Metadata == nil {
		e.Metadata = map[string]string{}
	}
	if e.Annotations == nil {
		e.Annotations = map[string]string{}
	}
	return e
}

func decodeContextDocument(data []byte) (*contextDocument, error) {
	if len(data) == 0 {
		return newContextDocument(), nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	d := &contextDocument{}
	if err := dec.Decode(d); err != nil {
		return nil, fmt.Errorf("parsing context.json: %w", err)
	}
	if d.Platforms == nil {
		d.Platforms = map[string]*platformEntry{}
	}
	for _, p := range d.Platforms {
		p.contextEntry = normalizeEntry(p.contextEntry)
		if p.Accounts == nil {
			p.Accounts = map[string]*accountEntry{}
		}
		for _, a := range p.Accounts {
			a.contextEntry = normalizeEntry(a.contextEntry)
			if a.Environments == nil {
				a.Environments = map[string]*environmentEntry{}
			}
			for _, e := range a.Environments {
				e.contextEntry = normalizeEntry(e.contextEntry)
				if e.Services == nil {
					e.Services = map[string]*serviceEntry{}
				}
				for _, s := range e.Services {
					s.contextEntry = normalizeEntry(s.contextEntry)
				}
			}
		}
	}
	return d, nil
}

func encodeContextDocument(d *contextDocument) ([]byte, error) {
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func loadContextDocument(ctx context.Context, s store.Store) (*contextDocument, string, error) {
	data, version, err := s.Get(ctx)
	if err != nil {
		return nil, "", err
	}
	d, err := decodeContextDocument(data)
	if err != nil {
		return nil, "", err
	}
	return d, version, nil
}

// mutateContextDocument applies fn to the current document, validates the
// result against the full taxonomy and writes it back with a conditional
// put, retrying from a fresh read when another writer got there first.
func mutateContextDocument(ctx context.Context, s store.Store, fn func(*contextDocument) error) (*contextDocument, error) {
	for attempt := 0; ; attempt++ {
		d, version, err := loadContextDocument(ctx, s)
		if err != nil {
			return nil, err
		}
		if err := fn(d); err != nil {
			return nil, err
		}
		if err := validateDocument(d); err != nil {
			return nil, fmt.Errorf("context.json would be invalid:\n%w", err)
		}
		d.Serial++
		data, err := encodeContextDocument(d)
		if err != nil {
			return nil, err
		}
		err = s.Put(ctx, data, version)
		if err == nil {
			return d, nil
		}
		if !errors.Is(err, store.ErrPreconditionFailed) || attempt+1 >= maxWriteAttempts {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(50<<attempt) * time.Millisecond):
		}
	}
}
