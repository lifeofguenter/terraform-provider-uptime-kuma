package provider

import (
	"context"
	"errors"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.ResourceWithConfigure   = (*apiKeyResource)(nil)
	_ resource.ResourceWithImportState = (*apiKeyResource)(nil)
)

type apiKeyResource struct {
	base
}

func newAPIKeyResource() resource.Resource {
	return &apiKeyResource{}
}

type apiKeyModel struct {
	ID      types.Int64       `tfsdk:"id"`
	Name    types.String      `tfsdk:"name"`
	Expires timetypes.RFC3339 `tfsdk:"expires"`
	Active  types.Bool        `tfsdk:"active"`
	Key     types.String      `tfsdk:"key"`
	Status  types.String      `tfsdk:"status"`
	Created timetypes.RFC3339 `tfsdk:"created_date"`
}

func (r *apiKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (r *apiKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An API key for Uptime Kuma's Prometheus `/metrics` endpoint, used as the basic auth " +
			"password with any user name. The key is only shown when it is created: an imported key has none.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "API key ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name. Changing it creates a new key.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"expires": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Optional:            true,
				MarkdownDescription: "When the key stops working, as an RFC 3339 timestamp. Unset never expires. Changing it creates a new key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"active": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the key works. Defaults to `true`.",
			},
			"key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`active`, `inactive` or `expired`.",
			},
			"created_date": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
				MarkdownDescription: "When the key was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *apiKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

func (r *apiKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiKeyModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var expires *time.Time

	if !plan.Expires.IsNull() {
		t, d := plan.Expires.ValueRFC3339Time()
		resp.Diagnostics.Append(d...)
		expires = &t
	}

	if resp.Diagnostics.HasError() {
		return
	}

	id, key, err := r.client.AddAPIKey(ctx, plan.Name.ValueString(), expires, plan.Active.ValueBool())
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create API key", err)

		return
	}

	plan.ID = types.Int64Value(id)
	plan.Key = types.StringValue(key)

	if !r.read(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.AddError("Create API key", "The new key is not in the server's list.")
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// read fills m from the server and reports whether the key exists.
func (r *apiKeyResource) read(ctx context.Context, m *apiKeyModel, diags *diag.Diagnostics) bool {
	k, err := r.client.GetAPIKey(ctx, m.ID.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		return false
	}

	if err != nil {
		errorDiag(diags, "Read API key", err)

		return true
	}

	m.Name = types.StringValue(k.Name)
	m.Active = types.BoolValue(bool(k.Active))
	m.Status = types.StringValue(k.Status)

	if k.Expires == nil || *k.Expires == "" {
		m.Expires = timetypes.NewRFC3339Null()
	} else {
		t, err := r.client.ParseServerTime(ctx, *k.Expires)
		if err != nil {
			errorDiag(diags, "Read API key", err)

			return true
		}

		if !m.Expires.IsNull() {
			// The configured text stands when it is the same instant.
			if prior, d := m.Expires.ValueRFC3339Time(); !d.HasError() && prior.Equal(t) {
				t = prior
			}
		}

		m.Expires = timetypes.NewRFC3339TimeValue(t)
	}

	if k.CreatedDate != "" {
		t, err := r.client.ParseServerTime(ctx, k.CreatedDate)
		if err == nil {
			m.Created = timetypes.NewRFC3339TimeValue(t.UTC())
		}
	}

	if m.Created.IsUnknown() {
		m.Created = timetypes.NewRFC3339Null()
	}

	if m.Key.IsUnknown() {
		m.Key = types.StringNull()
	}

	return true
}

func (r *apiKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiKeyModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if !r.read(ctx, &state, &resp.Diagnostics) {
		resp.State.RemoveResource(ctx)

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *apiKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state apiKeyModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.Active.Equal(state.Active) {
		if err := r.client.SetAPIKeyActive(ctx, state.ID.ValueInt64(), plan.Active.ValueBool()); err != nil {
			errorDiag(&resp.Diagnostics, "Update API key", err)

			return
		}
	}

	plan.ID = state.ID
	plan.Key = state.Key
	plan.Created = state.Created
	r.read(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *apiKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteAPIKey(ctx, id.ValueInt64()); err != nil {
		errorDiag(&resp.Diagnostics, "Delete API key", err)
	}
}

func (r *apiKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}
