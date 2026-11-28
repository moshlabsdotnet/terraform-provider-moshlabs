// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
)

type GCS struct {
	object *storage.ObjectHandle
}

func NewGCS(ctx context.Context, bucket string) (*GCS, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("creating GCS client: %w", err)
	}
	return &GCS{object: client.Bucket(bucket).Object(ObjectName)}, nil
}

func (g *GCS) Get(ctx context.Context) ([]byte, string, error) {
	r, err := g.object.NewReader(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("reading gs://%s/%s: %w", g.object.BucketName(), ObjectName, err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, "", fmt.Errorf("reading gs://%s/%s: %w", g.object.BucketName(), ObjectName, err)
	}
	return data, strconv.FormatInt(r.Attrs.Generation, 10), nil
}

func (g *GCS) Put(ctx context.Context, data []byte, ifVersion string) error {
	cond := storage.Conditions{DoesNotExist: true}
	if ifVersion != "" {
		gen, err := strconv.ParseInt(ifVersion, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid GCS generation %q: %w", ifVersion, err)
		}
		cond = storage.Conditions{GenerationMatch: gen}
	}
	w := g.object.If(cond).NewWriter(ctx)
	w.ContentType = "application/json"
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return g.writeErr(err)
	}
	if err := w.Close(); err != nil {
		return g.writeErr(err)
	}
	return nil
}

func (g *GCS) writeErr(err error) error {
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusPreconditionFailed {
		return ErrPreconditionFailed
	}
	return fmt.Errorf("writing gs://%s/%s: %w", g.object.BucketName(), ObjectName, err)
}
