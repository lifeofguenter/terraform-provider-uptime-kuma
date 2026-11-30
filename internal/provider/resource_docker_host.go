package provider

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.ResourceWithConfigure   = (*dockerHostResource)(nil)
	_ resource.ResourceWithImportState = (*dockerHostResource)(nil)
)

type dockerHostResource struct {
	base
}

func newDockerHostResource() resource.Resource {
	return &dockerHostResource{}
}

type dockerHostModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	DockerType   types.String `tfsdk:"docker_type"`
	DockerDaemon types.String `tfsdk:"docker_daemon"`
}

func (m *dockerHostModel) set(h kuma.DockerHost) {
	m.ID = types.Int64Value(int64(h.ID))
	m.Name = types.StringValue(h.Name)
	m.DockerType = types.StringValue(h.DockerType)
	m.DockerDaemon = types.StringValue(h.DockerDaemon)
}

func (r *dockerHostResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_docker_host"
}

func (r *dockerHostResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Docker daemon `docker` monitors look their container up on, with the monitor's `docker_host_id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Docker host ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"docker_type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "How the daemon is reached: `socket` or `tcp`.",
				Validators:          []validator.String{stringvalidator.OneOf("socket", "tcp")},
			},
			"docker_daemon": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Socket path for `socket`, e.g. `/var/run/docker.sock`, or address for `tcp`, " +
					"e.g. `tcp://docker.example.com:2375`.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *dockerHostResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

func (m dockerHostModel) host(id int64) kuma.DockerHost {
	return kuma.DockerHost{
		ID:           kuma.Int(id),
		Name:         m.Name.ValueString(),
		DockerType:   m.DockerType.ValueString(),
		DockerDaemon: m.DockerDaemon.ValueString(),
	}
}

func (r *dockerHostResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dockerHostModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.SaveDockerHost(ctx, plan.host(0))
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create Docker host", err)

		return
	}

	plan.set(plan.host(id))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *dockerHostResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dockerHostModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	h, err := r.client.GetDockerHost(ctx, state.ID.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		errorDiag(&resp.Diagnostics, "Read Docker host", err)

		return
	}

	state.set(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *dockerHostResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dockerHostModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.SaveDockerHost(ctx, plan.host(state.ID.ValueInt64())); err != nil {
		errorDiag(&resp.Diagnostics, "Update Docker host", err)

		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *dockerHostResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteDockerHost(ctx, id.ValueInt64()); err != nil && !errors.Is(err, kuma.ErrNotFound) {
		errorDiag(&resp.Diagnostics, "Delete Docker host", err)
	}
}

func (r *dockerHostResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}
