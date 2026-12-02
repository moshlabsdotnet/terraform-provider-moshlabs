// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"fmt"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/moshlabsdotnet/terraform-provider-moshlabs/internal/provider/store"
)

var _ provider.Provider = &MoshlabsProvider{}

type MoshlabsProvider struct {
	version string
	store   store.Store
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &MoshlabsProvider{version: version}
	}
}

type providerModel struct {
	Platform types.String  `tfsdk:"platform"`
	Backend  *backendModel `tfsdk:"backend"`
}

type backendModel struct {
	GCS *gcsBackendModel `tfsdk:"gcs"`
	S3  *s3BackendModel  `tfsdk:"s3"`
}

type gcsBackendModel struct {
	Bucket types.String `tfsdk:"bucket"`
}

type s3BackendModel struct {
	Bucket types.String `tfsdk:"bucket"`
	Region types.String `tfsdk:"region"`
}

// providerData is handed to every resource and data source. The store is
// opened on first use so configurations that never touch moshlabs_context
// need neither a backend nor cloud credentials.
type providerData struct {
	terraformVersion string
	platform         string
	platformErr      error
	openStore        func(context.Context) (store.Store, error)

	once     sync.Once
	st       store.Store
	storeErr error
}

func (p *providerData) requirePlatform() (string, error) {
	if p.platformErr != nil {
		return "", p.platformErr
	}
	return p.platform, nil
}

func (p *providerData) store(ctx context.Context) (store.Store, error) {
	p.once.Do(func() {
		p.st, p.storeErr = p.openStore(ctx)
	})
	return p.st, p.storeErr
}

func (p *MoshlabsProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "moshlabs"
	resp.Version = p.version
}

func (p *MoshlabsProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Mosh Labs platform primitives: a persisted, validated context taxonomy (platform/account/environment/service) stored in a cloud bucket, plus resource naming and state shims.",
		Attributes: map[string]schema.Attribute{
			"platform": schema.StringAttribute{
				Description: "The platform this configuration operates on. `moshlabs_context` resources are always written under this platform, and `moshlabs_context` data sources read it unless they set their own `platform`. Required when any `moshlabs_context` resource or data source is used.",
				Optional:    true,
			},
			"backend": schema.SingleNestedAttribute{
				Description: "The cloud bucket holding the organization's `context.json`. Set exactly one of `gcs` or `s3`. Credentials come from the cloud SDK's default chain. Required when any `moshlabs_context` resource or data source is used.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"gcs": schema.SingleNestedAttribute{
						Description: "Google Cloud Storage bucket. Authenticates with Application Default Credentials.",
						Optional:    true,
						Attributes: map[string]schema.Attribute{
							"bucket": schema.StringAttribute{Description: "Bucket name.", Required: true},
						},
					},
					"s3": schema.SingleNestedAttribute{
						Description: "Amazon S3 bucket. Authenticates with the AWS default credential chain.",
						Optional:    true,
						Attributes: map[string]schema.Attribute{
							"bucket": schema.StringAttribute{Description: "Bucket name.", Required: true},
							"region": schema.StringAttribute{Description: "Bucket region.", Required: true},
						},
					},
				},
			},
		},
	}
}

func (p *MoshlabsProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	data := &providerData{terraformVersion: req.TerraformVersion}

	switch {
	case config.Platform.IsUnknown():
		data.platformErr = fmt.Errorf("the provider's platform is not known until apply")
	case config.Platform.IsNull():
		data.platformErr = fmt.Errorf("the provider's platform argument must be set to use moshlabs_context")
	default:
		data.platform = config.Platform.ValueString()
		if err := validateName(scopePlatform, data.platform); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("platform"), "Invalid platform", err.Error())
		}
	}

	open, diags := p.storeOpener(config.Backend)
	resp.Diagnostics.Append(diags...)
	data.openStore = open

	resp.ResourceData = data
	resp.DataSourceData = data
}

func (p *MoshlabsProvider) storeOpener(b *backendModel) (func(context.Context) (store.Store, error), diag.Diagnostics) {
	var diags diag.Diagnostics
	if p.store != nil {
		return func(context.Context) (store.Store, error) { return p.store, nil }, diags
	}
	fail := func(msg string) func(context.Context) (store.Store, error) {
		return func(context.Context) (store.Store, error) { return nil, fmt.Errorf("%s", msg) }
	}
	if b == nil {
		return fail("the provider's backend argument must be set to use moshlabs_context"), diags
	}
	if (b.GCS == nil) == (b.S3 == nil) {
		diags.AddAttributeError(path.Root("backend"), "Invalid backend", "Set exactly one of backend.gcs or backend.s3.")
		return fail("invalid backend"), diags
	}
	if b.GCS != nil {
		if b.GCS.Bucket.IsUnknown() {
			return fail("the provider's backend is not known until apply"), diags
		}
		bucket := b.GCS.Bucket.ValueString()
		return func(ctx context.Context) (store.Store, error) { return store.NewGCS(ctx, bucket) }, diags
	}
	if b.S3.Bucket.IsUnknown() || b.S3.Region.IsUnknown() {
		return fail("the provider's backend is not known until apply"), diags
	}
	bucket, region := b.S3.Bucket.ValueString(), b.S3.Region.ValueString()
	return func(ctx context.Context) (store.Store, error) { return store.NewS3(ctx, bucket, region) }, diags
}

func (p *MoshlabsProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewContextDataSource,
		NewResourceDataSource,
		NewReferenceDataSource,
	}
}

func (p *MoshlabsProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewContextResource,
		NewStateResource,
	}
}

func providerDataFrom(raw any) (*providerData, error) {
	if raw == nil {
		return nil, nil
	}
	data, ok := raw.(*providerData)
	if !ok {
		return nil, fmt.Errorf("expected *providerData, got %T. This is a provider bug", raw)
	}
	return data, nil
}
