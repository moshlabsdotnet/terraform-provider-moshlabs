// Copyright 2026 Mosh Labs
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &ContextResource{}
	_ resource.ResourceWithConfigure   = &ContextResource{}
	_ resource.ResourceWithModifyPlan  = &ContextResource{}
	_ resource.ResourceWithImportState = &ContextResource{}
)

func NewContextResource() resource.Resource {
	return &ContextResource{}
}

type ContextResource struct {
	data *providerData
}

type contextResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Init        types.Object `tfsdk:"init"`
	Account     types.String `tfsdk:"account"`
	Environment types.String `tfsdk:"environment"`
	Service     types.String `tfsdk:"service"`
	Metadata    types.Map    `tfsdk:"metadata"`
	Annotations types.Map    `tfsdk:"annotations"`
	Context     types.Object `tfsdk:"context"`
}

var contextInitAttrTypes = map[string]attr.Type{
	"platform":    types.StringType,
	"account":     types.StringType,
	"environment": types.StringType,
	"service":     types.StringType,
}

func (r *ContextResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_context"
}

func (r *ContextResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	data, err := providerDataFrom(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", err.Error())
		return
	}
	r.data = data
}

func (r *ContextResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	contextAttrs := map[string]schema.Attribute{}
	for name, t := range contextAttrTypes {
		if mt, ok := t.(types.MapType); ok {
			contextAttrs[name] = schema.MapAttribute{Description: contextAttrDescriptions[name], ElementType: mt.ElemType, Computed: true}
		} else {
			contextAttrs[name] = schema.StringAttribute{Description: contextAttrDescriptions[name], Computed: true}
		}
	}

	resp.Schema = schema.Schema{
		Description: "Manages one context entry in the organization's `context.json`, under the provider's `platform`. Every write is validated against the full context taxonomy, so context.json is always valid.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The context's position: `platform[/account[/environment[/service]]]`.",
				Computed:    true,
			},
			"init": schema.SingleNestedAttribute{
				Description: "The context of a higher scope to build on, e.g. another `moshlabs_context` resource's `context` or a `moshlabs_context` data source. Only its coordinates are used; the parent must exist in context.json and belong to the provider's platform.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"platform":    schema.StringAttribute{Optional: true},
					"account":     schema.StringAttribute{Optional: true},
					"environment": schema.StringAttribute{Optional: true},
					"service":     schema.StringAttribute{Optional: true},
				},
			},
			"account": schema.StringAttribute{
				Description: "Account name. Leave unset (and unset in init) to manage the platform context itself.",
				Optional:    true,
			},
			"environment": schema.StringAttribute{
				Description: "Environment name. Requires an account.",
				Optional:    true,
			},
			"service": schema.StringAttribute{
				Description: "Service name. Requires an environment.",
				Optional:    true,
			},
			"metadata": schema.MapAttribute{
				Description: "Metadata for this context's own scope only. platform: `organization`, `status`, `control_plane` (all required); account: `ecosystem`, `cloud` (required, immutable), `region`; environment: `region`; service: `version`. Any other key is an error.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"annotations": schema.MapAttribute{
				Description: "Free-form `<dns-prefix>/<path>` keyed data for downstream consumers, e.g. `cloud.moshlabs.net/gcp/project_id`. Only the key format is validated.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"context": schema.SingleNestedAttribute{
				Description: "The resolved context, shaped like the `moshlabs_context` data source. Pass this to modules, `moshlabs_resource`, or a child's `init`.",
				Computed:    true,
				Attributes:  contextAttrs,
			},
		},
	}
}

// coords resolves the context's position from init and the direct
// coordinate attributes. known is false while any input is unknown.
func (m contextResourceModel) coords(platform string) (c contextCoords, known bool, err error) {
	c.Platform = platform
	var initVals map[string]attr.Value
	if !m.Init.IsNull() {
		if m.Init.IsUnknown() {
			return c, false, nil
		}
		initVals = m.Init.Attributes()
	}
	pick := func(name string, direct types.String) (string, bool, error) {
		var fromInit types.String
		if v, ok := initVals[name].(types.String); ok {
			fromInit = v
		} else {
			fromInit = types.StringNull()
		}
		if direct.IsUnknown() || fromInit.IsUnknown() {
			return "", false, nil
		}
		if !direct.IsNull() && !fromInit.IsNull() && direct.ValueString() != fromInit.ValueString() {
			return "", true, fmt.Errorf("%s is set to %q but init.%s is %q", name, direct.ValueString(), name, fromInit.ValueString())
		}
		if !direct.IsNull() {
			return direct.ValueString(), true, nil
		}
		if !fromInit.IsNull() {
			return fromInit.ValueString(), true, nil
		}
		return "", true, nil
	}

	initPlatform, ok, _ := pick("platform", types.StringNull())
	if !ok {
		return c, false, nil
	}
	if initPlatform != "" && initPlatform != platform {
		return c, true, fmt.Errorf("init belongs to platform %q, but this provider writes to platform %q", initPlatform, platform)
	}

	known = true
	for _, f := range []struct {
		name   string
		direct types.String
		dst    *string
	}{
		{"account", m.Account, &c.Account},
		{"environment", m.Environment, &c.Environment},
		{"service", m.Service, &c.Service},
	} {
		v, ok, err := pick(f.name, f.direct)
		if err != nil {
			return c, true, err
		}
		known = known && ok
		*f.dst = v
	}
	if !known {
		return c, false, nil
	}
	if c.Environment != "" && c.Account == "" {
		return c, true, fmt.Errorf("environment %q requires an account", c.Environment)
	}
	if c.Service != "" && c.Environment == "" {
		return c, true, fmt.Errorf("service %q requires an environment", c.Service)
	}
	return c, true, nil
}

func (r *ContextResource) platform(diags *diag.Diagnostics) (string, bool) {
	if r.data == nil {
		diags.AddError("Provider not configured", "The moshlabs provider has not been configured.")
		return "", false
	}
	platform, err := r.data.requirePlatform()
	if err != nil {
		diags.AddError("Provider platform required", err.Error())
		return "", false
	}
	return platform, true
}

func addErrors(diags *diag.Diagnostics, summary string, errs []error) {
	for _, err := range errs {
		diags.AddError(summary, err.Error())
	}
}

func (r *ContextResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan contextResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	platform, ok := r.platform(&resp.Diagnostics)
	if !ok {
		return
	}

	c, known, err := plan.coords(platform)
	if err != nil {
		resp.Diagnostics.AddError("Invalid context position", err.Error())
		return
	}
	if !known {
		plan.ID = types.StringUnknown()
		plan.Context = types.ObjectUnknown(contextAttrTypes)
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
		return
	}

	for i, name := range c.names() {
		if err := validateName(scopes[i], name); err != nil {
			resp.Diagnostics.AddError("Invalid context name", err.Error())
		}
	}
	metadata, metadataKnown := knownStringMap(plan.Metadata)
	if metadataKnown {
		addErrors(&resp.Diagnostics, "Invalid context metadata", validateMetadata(c.scope(), metadata))
	}
	if annotations, ok := knownStringMap(plan.Annotations); ok {
		addErrors(&resp.Diagnostics, "Invalid context annotations", validateAnnotations(annotations))
	}
	if resp.Diagnostics.HasError() {
		return
	}

	creating := req.State.Raw.IsNull()
	plan.ID = types.StringValue(c.id())
	plan.Context = pendingContextObject(c)

	if !creating {
		var state contextResourceModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if state.ID.ValueString() != c.id() {
			creating = true
			resp.RequiresReplace.Append(path.Root("id"))
			for _, p := range []struct {
				name        string
				planned, at attr.Value
			}{
				{"init", plan.Init, state.Init},
				{"account", plan.Account, state.Account},
				{"environment", plan.Environment, state.Environment},
				{"service", plan.Service, state.Service},
			} {
				if !p.planned.Equal(p.at) {
					resp.RequiresReplace.Append(path.Root(p.name))
				}
			}
		} else {
			if prior, ok := knownStringMap(state.Metadata); ok && metadataKnown {
				addErrors(&resp.Diagnostics, "Immutable context metadata", validateImmutableMetadata(c.scope(), prior, metadata))
				if resp.Diagnostics.HasError() {
					return
				}
			}
			if plan.Metadata.Equal(state.Metadata) {
				if plan.Annotations.Equal(state.Annotations) {
					plan.Context = state.Context
				} else {
					attrs := maps.Clone(state.Context.Attributes())
					attrs["annotations"] = types.MapUnknown(types.StringType)
					plan.Context = types.ObjectValueMust(contextAttrTypes, attrs)
				}
			}
		}
	}

	if creating && r.data != nil {
		st, err := r.data.store(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Unable to open context backend", err.Error())
			return
		}
		doc, _, err := loadContextDocument(ctx, st)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read context.json", err.Error())
			return
		}
		if doc.entry(c) != nil {
			resp.Diagnostics.AddError("Context already exists",
				fmt.Sprintf("%s %q already exists in context.json. Import it with: terraform import <address> %s", c.scope(), c.id(), c.id()))
			return
		}
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func (r *ContextResource) entryFromPlan(plan contextResourceModel) contextEntry {
	metadata, _ := knownStringMap(plan.Metadata)
	annotations, _ := knownStringMap(plan.Annotations)
	return contextEntry{Metadata: metadata, Annotations: annotations}
}

func (r *ContextResource) write(ctx context.Context, plan *contextResourceModel, diags *diag.Diagnostics, create bool) {
	platform, ok := r.platform(diags)
	if !ok {
		return
	}
	c, _, err := plan.coords(platform)
	if err != nil {
		diags.AddError("Invalid context position", err.Error())
		return
	}
	st, err := r.data.store(ctx)
	if err != nil {
		diags.AddError("Unable to open context backend", err.Error())
		return
	}
	entry := r.entryFromPlan(*plan)
	doc, err := mutateContextDocument(ctx, st, func(d *contextDocument) error {
		existing := d.entry(c)
		if create && existing != nil {
			return fmt.Errorf("%s %q already exists in context.json", c.scope(), c.id())
		}
		if !create {
			if existing == nil {
				return fmt.Errorf("%s %q no longer exists in context.json", c.scope(), c.id())
			}
			if errs := validateImmutableMetadata(c.scope(), existing.Metadata, entry.Metadata); len(errs) > 0 {
				return errors.Join(errs...)
			}
		}
		return d.setEntry(c, entry)
	})
	if err != nil {
		diags.AddError("Unable to write context", err.Error())
		return
	}
	result, err := doc.resolve(c)
	if err != nil {
		diags.AddError("Unable to resolve context", err.Error())
		return
	}
	obj, d := contextResultObject(ctx, result)
	diags.Append(d...)
	plan.ID = types.StringValue(c.id())
	plan.Context = obj
}

func (r *ContextResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contextResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, &resp.Diagnostics, true)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ContextResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan contextResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, &resp.Diagnostics, false)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ContextResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state contextResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := parseContextID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid context id", err.Error())
		return
	}
	if r.data == nil {
		resp.Diagnostics.AddError("Provider not configured", "The moshlabs provider has not been configured.")
		return
	}
	st, err := r.data.store(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to open context backend", err.Error())
		return
	}
	doc, _, err := loadContextDocument(ctx, st)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read context.json", err.Error())
		return
	}
	e := doc.entry(c)
	if e == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	result, err := doc.resolve(c)
	if err != nil {
		resp.Diagnostics.AddError("Unable to resolve context", err.Error())
		return
	}
	obj, diags := contextResultObject(ctx, result)
	resp.Diagnostics.Append(diags...)
	state.Metadata = storedStringMap(e.Metadata, state.Metadata)
	state.Annotations = storedStringMap(e.Annotations, state.Annotations)
	state.Context = obj
	if state.Init.IsUnknown() {
		state.Init = types.ObjectNull(contextInitAttrTypes)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ContextResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contextResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := parseContextID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid context id", err.Error())
		return
	}
	if r.data == nil {
		resp.Diagnostics.AddError("Provider not configured", "The moshlabs provider has not been configured.")
		return
	}
	st, err := r.data.store(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to open context backend", err.Error())
		return
	}
	if _, err := mutateContextDocument(ctx, st, func(d *contextDocument) error {
		return d.removeEntry(c)
	}); err != nil {
		resp.Diagnostics.AddError("Unable to delete context", err.Error())
	}
}

func (r *ContextResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	c, err := parseContextID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	platform, ok := r.platform(&resp.Diagnostics)
	if !ok {
		return
	}
	if c.Platform != platform {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("context %q belongs to platform %q, but this provider manages platform %q", req.ID, c.Platform, platform))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), c.id())...)
}
