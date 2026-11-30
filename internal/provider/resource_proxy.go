package provider

import (
	"context"
	"errors"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.ResourceWithConfigure   = (*proxyResource)(nil)
	_ resource.ResourceWithImportState = (*proxyResource)(nil)
)

type proxyResource struct {
	base
}

func newProxyResource() resource.Resource {
	return &proxyResource{}
}

type proxyModel struct {
	ID            types.Int64  `tfsdk:"id"`
	Protocol      types.String `tfsdk:"protocol"`
	Host          types.String `tfsdk:"host"`
	Port          types.Int64  `tfsdk:"port"`
	Username      types.String `tfsdk:"username"`
	Password      types.String `tfsdk:"password"`
	Default       types.Bool   `tfsdk:"default"`
	ApplyExisting types.Bool   `tfsdk:"apply_existing"`
}

func (m *proxyModel) set(p kuma.Proxy) {
	m.ID = types.Int64Value(int64(p.ID))
	m.Protocol = types.StringValue(p.Protocol)
	m.Host = types.StringValue(p.Host)
	m.Port = types.Int64Value(int64(p.Port))
	m.Default = types.BoolValue(bool(p.Default))

	if p.Auth {
		m.Username = nullIfEmpty(p.Username)
		m.Password = nullIfEmpty(p.Password)
	} else {
		m.Username = types.StringNull()
		m.Password = types.StringNull()
	}

	if m.ApplyExisting.IsNull() || m.ApplyExisting.IsUnknown() {
		m.ApplyExisting = types.BoolValue(false)
	}
}

func (r *proxyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_proxy"
}

func (r *proxyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A proxy HTTP monitors can send their requests through, with the monitor's `proxy_id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Proxy ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"protocol": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Protocol: `" + strings.Join(kuma.ProxyProtocols, "`, `") + "`.",
				Validators:          []validator.String{stringvalidator.OneOf(kuma.ProxyProtocols...)},
			},
			"host": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Host name or address.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Port.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"username": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "User, when the proxy asks for a login.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("password")),
				},
			},
			"password": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Password, when the proxy asks for a login.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("username")),
				},
			},
			"default": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Set on monitors created in the web interface. Only one proxy is the default. Defaults to `false`.",
			},
			"apply_existing": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Set on every monitor that exists when the proxy is saved. " +
					"Monitors managed here then plan to take it off again unless their `proxy_id` is this proxy. Defaults to `false`.",
			},
		},
	}
}

func (r *proxyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

func (r *proxyResource) save(ctx context.Context, id int64, plan proxyModel) (int64, error) {
	return r.client.SaveProxy(ctx, kuma.Proxy{
		ID:       kuma.Int(id),
		Protocol: plan.Protocol.ValueString(),
		Host:     plan.Host.ValueString(),
		Port:     kuma.Int(plan.Port.ValueInt64()),
		Auth:     kuma.Bool(!plan.Username.IsNull()),
		Username: plan.Username.ValueString(),
		Password: plan.Password.ValueString(),
		Default:  kuma.Bool(plan.Default.ValueBool()),
	}, plan.ApplyExisting.ValueBool())
}

func (r *proxyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan proxyModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.save(ctx, 0, plan)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create proxy", err)

		return
	}

	r.readInto(ctx, id, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *proxyResource) readInto(ctx context.Context, id int64, m *proxyModel, diags interface{ AddError(string, string) }) {
	p, err := r.client.GetProxy(ctx, id)
	if err != nil {
		diags.AddError("Read proxy", err.Error())

		return
	}

	m.set(p)
}

func (r *proxyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state proxyModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	p, err := r.client.GetProxy(ctx, state.ID.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		errorDiag(&resp.Diagnostics, "Read proxy", err)

		return
	}

	state.set(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *proxyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state proxyModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.save(ctx, state.ID.ValueInt64(), plan); err != nil {
		errorDiag(&resp.Diagnostics, "Update proxy", err)

		return
	}

	r.readInto(ctx, state.ID.ValueInt64(), &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *proxyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteProxy(ctx, id.ValueInt64()); err != nil && !errors.Is(err, kuma.ErrNotFound) {
		errorDiag(&resp.Diagnostics, "Delete proxy", err)
	}
}

func (r *proxyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}
