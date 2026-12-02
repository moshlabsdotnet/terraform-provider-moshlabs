// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &ReferenceDataSource{}
	_ datasource.DataSourceWithConfigure = &ReferenceDataSource{}
)

func NewReferenceDataSource() datasource.DataSource {
	return &ReferenceDataSource{}
}

type ReferenceDataSource struct {
	data *providerData
}

type referenceStartModel struct {
	Platform    types.String `tfsdk:"platform"`
	Account     types.String `tfsdk:"account"`
	Environment types.String `tfsdk:"environment"`
	Service     types.String `tfsdk:"service"`
	Scope       types.String `tfsdk:"scope"`
	Metadata    types.Map    `tfsdk:"metadata"`
	Annotations types.Map    `tfsdk:"annotations"`
	Labels      types.Map    `tfsdk:"labels"`
}

type referenceDataSourceModel struct {
	Ref       types.String         `tfsdk:"ref"`
	From      *referenceStartModel `tfsdk:"from"`
	Canonical types.String         `tfsdk:"canonical"`
	Name      types.String         `tfsdk:"name"`
	Context   types.Object         `tfsdk:"context"`
	Resource  types.Object         `tfsdk:"resource"`
}

var referenceResourceAttrTypes = map[string]attr.Type{
	"name":       types.StringType,
	"delimiter":  types.StringType,
	"scoped":     types.BoolType,
	"root_scope": types.StringType,
	"result":     types.StringType,
}

var referenceResourceDefaults = struct {
	delimiter string
	scoped    bool
	rootScope string
}{"-", true, "environment"}

func (d *ReferenceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_reference"
}

func (d *ReferenceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	data, err := providerDataFrom(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type", err.Error())
		return
	}
	d.data = data
}

func (d *ReferenceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	startAttrs := map[string]schema.Attribute{}
	for _, k := range []string{"platform", "account", "environment", "service", "scope"} {
		startAttrs[k] = schema.StringAttribute{Optional: true}
	}
	for _, k := range []string{"metadata", "annotations", "labels"} {
		startAttrs[k] = schema.MapAttribute{ElementType: types.StringType, Optional: true}
	}

	contextAttrs := map[string]schema.Attribute{}
	for k, t := range contextAttrTypes {
		if _, isMap := t.(types.MapType); isMap {
			contextAttrs[k] = schema.MapAttribute{Description: contextAttrDescriptions[k], ElementType: types.StringType, Computed: true}
		} else {
			contextAttrs[k] = schema.StringAttribute{Description: contextAttrDescriptions[k], Computed: true}
		}
	}

	resp.Schema = schema.Schema{
		Description: "Resolves a reference string (`[platform:][path][#name]`) to exactly one context in the organization's `context.json`, relative to a starting context. See the References guide for the syntax.",
		Attributes: map[string]schema.Attribute{
			"ref": schema.StringAttribute{
				Description: "The reference, e.g. `billing#invoices` (sibling), `./billing` (child), `../..#events`, `core:ledger`, `/acme-prod/prod/api`. An empty string is the starting context itself.",
				Required:    true,
			},
			"from": schema.SingleNestedAttribute{
				Description: "The context relative paths resolve from, typically the caller's own (`var.context`, a `moshlabs_context` resource's `context`, or another `moshlabs_reference`'s `context`). Only platform/account/environment/service are read. Defaults to the provider's platform.",
				Optional:    true,
				Attributes:  startAttrs,
			},
			"canonical": schema.StringAttribute{
				Description: "`platform[/account[/environment[/service]]][#name]`. Two references name the same resource if and only if their canonical forms are equal.",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "The `#name` part, or null.",
				Computed:    true,
			},
			"context": schema.SingleNestedAttribute{
				Description: "The resolved context, shaped like a `moshlabs_context` resource's `context`. Pass it to modules or another reference's `from`.",
				Computed:    true,
				Attributes:  contextAttrs,
			},
			"resource": schema.SingleNestedAttribute{
				Description: "What a `moshlabs_resource` data source returns for the resolved `context` and `#name` with its defaults. `result` is null when the resolved context and name produce no name (e.g. an account-scoped reference without `#name`).",
				Computed:    true,
				Attributes: map[string]schema.Attribute{
					"name":       schema.StringAttribute{Description: "The `#name` part, or null.", Computed: true},
					"delimiter":  schema.StringAttribute{Description: "Always \"-\".", Computed: true},
					"scoped":     schema.BoolAttribute{Description: "Always true.", Computed: true},
					"root_scope": schema.StringAttribute{Description: "Always \"environment\".", Computed: true},
					"result":     schema.StringAttribute{Description: "The computed resource name.", Computed: true},
				},
			},
		},
	}
}

func (d *ReferenceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config referenceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.data == nil {
		resp.Diagnostics.AddError("Provider not configured", "The moshlabs provider has not been configured.")
		return
	}

	ref, err := parseReference(config.Ref.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid reference", err.Error())
		return
	}

	var start contextCoords
	if config.From != nil {
		start = contextCoords{
			Platform:    config.From.Platform.ValueString(),
			Account:     config.From.Account.ValueString(),
			Environment: config.From.Environment.ValueString(),
			Service:     config.From.Service.ValueString(),
		}
	}
	if start.Platform == "" {
		platform, err := d.data.requirePlatform()
		if err != nil {
			resp.Diagnostics.AddError("Unable to resolve reference", err.Error())
			return
		}
		start.Platform = platform
	}
	if (start.Service != "" && start.Environment == "") || (start.Environment != "" && start.Account == "") {
		resp.Diagnostics.AddError("Unable to resolve reference", "from must set account, environment and service top-down with no gaps")
		return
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

	target, err := doc.resolveReference(start, ref)
	if err != nil {
		resp.Diagnostics.AddError("Unable to resolve reference", err.Error())
		return
	}
	result, err := doc.resolve(target)
	if err != nil {
		resp.Diagnostics.AddError("Unable to resolve reference", err.Error())
		return
	}
	obj, diags := contextResultObject(ctx, result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	config.Canonical = types.StringValue(canonicalReference(target, ref.Name))
	config.Name = types.StringNull()
	if ref.Name != "" {
		config.Name = types.StringValue(ref.Name)
	}
	config.Context = obj

	var name *string
	if ref.Name != "" {
		name = strptr(ref.Name)
	}
	def := referenceResourceDefaults
	resourceName, err := computeResourceName(resourceNameInput{
		Account:     result.Account,
		Environment: result.Environment,
		Service:     result.Service,
		Name:        name,
		Delimiter:   &def.delimiter,
		Scoped:      &def.scoped,
		RootScope:   &def.rootScope,
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to compute resource name", err.Error())
		return
	}
	resultValue := types.StringNull()
	if resourceName != "" {
		resultValue = types.StringValue(resourceName)
	}
	res, diags := types.ObjectValue(referenceResourceAttrTypes, map[string]attr.Value{
		"name":       config.Name,
		"delimiter":  types.StringValue(def.delimiter),
		"scoped":     types.BoolValue(def.scoped),
		"root_scope": types.StringValue(def.rootScope),
		"result":     resultValue,
	})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Resource = res
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
