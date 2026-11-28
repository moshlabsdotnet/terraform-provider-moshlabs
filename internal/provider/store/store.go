// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
)

const ObjectName = "context.json"

var ErrPreconditionFailed = errors.New("context.json was modified concurrently")

// Store reads and conditionally writes context.json. Get returns an empty
// version when the object does not exist; Put with an empty ifVersion only
// succeeds if the object still does not exist.
type Store interface {
	Get(ctx context.Context) (data []byte, version string, err error)
	Put(ctx context.Context, data []byte, ifVersion string) error
}
