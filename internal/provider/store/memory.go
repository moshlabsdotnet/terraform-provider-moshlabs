// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"strconv"
	"sync"
)

type Memory struct {
	mu         sync.Mutex
	data       []byte
	generation int

	// BeforePut, when set, runs inside Put before the precondition check,
	// letting tests simulate a concurrent writer.
	BeforePut func(m *Memory)
}

func NewMemory() *Memory {
	return &Memory{}
}

func (m *Memory) Get(_ context.Context) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.getLocked()
}

func (m *Memory) Put(_ context.Context, data []byte, ifVersion string) error {
	if m.BeforePut != nil {
		hook := m.BeforePut
		m.BeforePut = nil
		hook(m)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, current, _ := m.getLocked(); current != ifVersion {
		return ErrPreconditionFailed
	}
	m.data = append([]byte(nil), data...)
	m.generation++
	return nil
}

// Set overwrites the stored object unconditionally.
func (m *Memory) Set(data []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = append([]byte(nil), data...)
	m.generation++
}

func (m *Memory) getLocked() ([]byte, string, error) {
	if m.data == nil {
		return nil, "", nil
	}
	return append([]byte(nil), m.data...), strconv.Itoa(m.generation), nil
}
