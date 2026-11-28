// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &ContextDataSource{}
	_ datasource.DataSourceWithConfigure = &ContextDataSource{}
)

func NewContextDataSource() datasource.DataSource {
	return &ContextDataSource{}
}

type ContextDataSource struct {
	data *providerData
}

type contextDataSourceModel struct {
	Platform    types.String `tfsdk:"platform"`
	Account     types.String `tfsdk:"account"`
	Environment types.String `tfsdk:"environment"`
	Service     types.String `tfsdk:"service"`
	Scope       types.String `tfsdk:"scope"`
	Metadata    types.Map    `tfsdk:"metadata"`
	Annotations types.Map    `tfsdk:"annotations"`
	Labels      types.Map    `tfsdk:"labels"`
}

func (d *ContextDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_context"
}

func (d *ContextDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	data, err := providerDataFrom(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type", err.Error())
		return
	}
	d.data = data
}

func (d *ContextDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a context from the organization's `context.json`. Read-only: the context must already exist (see the `moshlabs_context` resource).",
		Attributes: map[string]schema.Attribute{
			"platform": schema.StringAttribute{
				Description: "Platform to read from. Defaults to the provider's `platform`; any platform in the organization can be read.",
				Optional:    true,
				Computed:    true,
			},
			"account": schema.StringAttribute{
				Description: "Account name. May be omitted when `environment` is set, since environment names are unique within a platform.",
				Optional:    true,
				Computed:    true,
			},
			"environment": schema.StringAttribute{
				Description: "Environment name.",
				Optional:    true,
				Computed:    true,
			},
			"service": schema.StringAttribute{
				Description: "Service name. Requires `environment`.",
				Optional:    true,
				Computed:    true,
			},
			"scope": schema.StringAttribute{
				Description: "Which level of the located context to return: \"platform\", \"account\", \"environment\", or \"service\". Defaults to the deepest coordinate set; must not be deeper than it.",
				Optional:    true,
				Computed:    true,
			},
			"metadata": schema.MapAttribute{
				Description: contextAttrDescriptions["metadata"],
				ElementType: types.StringType,
				Computed:    true,
			},
			"annotations": schema.MapAttribute{
				Description: contextAttrDescriptions["annotations"],
				ElementType: types.StringType,
				Computed:    true,
			},
			"labels": schema.MapAttribute{
				Description: contextAttrDescriptions["labels"],
				ElementType: types.StringType,
				Computed:    true,
			},
		},
	}
}

func (d *ContextDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config contextDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.data == nil {
		resp.Diagnostics.AddError("Provider not configured", "The moshlabs provider has not been configured.")
		return
	}

	c := contextCoords{
		Platform:    config.Platform.ValueString(),
		Account:     config.Account.ValueString(),
		Environment: config.Environment.ValueString(),
		Service:     config.Service.ValueString(),
	}
	if c.Platform == "" {
		platform, err := d.data.requirePlatform()
		if err != nil {
			resp.Diagnostics.AddError("Unable to read context", err.Error())
			return
		}
		c.Platform = platform
	}

	st, err := d.data.store(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to open context backend", err.Error())
		return
	}
	doc, _, err := loadContextDocument(ctx, st)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read context.json", err.Error())
		return
	}

	result, err := lookupContext(doc, c, config.Scope.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read context", err.Error())
		return
	}

	vals, diags := contextResultValues(ctx, result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := contextDataSourceModel{
		Platform:    vals["platform"].(types.String),
		Account:     vals["account"].(types.String),
		Environment: vals["environment"].(types.String),
		Service:     vals["service"].(types.String),
		Scope:       vals["scope"].(types.String),
		Metadata:    vals["metadata"].(types.Map),
		Annotations: vals["annotations"].(types.Map),
		Labels:      vals["labels"].(types.Map),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// lookupContext locates a context from possibly-partial coordinates and
// resolves it at the requested scope (default: the deepest coordinate set).
func lookupContext(doc *contextDocument, c contextCoords, scope string) (contextResult, error) {
	if c.Service != "" && c.Environment == "" {
		return contextResult{}, fmt.Errorf("service %q requires an environment", c.Service)
	}
	if c.Environment != "" && c.Account == "" {
		account, err := doc.findEnvironmentAccount(c.Platform, c.Environment)
		if err != nil {
			return contextResult{}, err
		}
		c.Account = account
	}
	deepest := c.scope()
	if scope == "" {
		scope = deepest
	}
	if scopeDepth(scope) < 0 {
		return contextResult{}, fmt.Errorf("scope must be one of %s, got %q", quoteJoin(scopes), scope)
	}
	if scopeDepth(scope) > scopeDepth(deepest) {
		return contextResult{}, fmt.Errorf("scope %q is deeper than the coordinates given, which locate a %s", scope, deepest)
	}
	if _, err := doc.resolve(c); err != nil {
		return contextResult{}, err
	}
	return doc.resolve(c.truncate(scope))
}
