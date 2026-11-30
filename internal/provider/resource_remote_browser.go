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
	_ resource.ResourceWithConfigure   = (*remoteBrowserResource)(nil)
	_ resource.ResourceWithImportState = (*remoteBrowserResource)(nil)
)

type remoteBrowserResource struct {
	base
}

func newRemoteBrowserResource() resource.Resource {
	return &remoteBrowserResource{}
}

type remoteBrowserModel struct {
	ID   types.Int64  `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
	URL  types.String `tfsdk:"url"`
}

func (m *remoteBrowserModel) set(b kuma.RemoteBrowser) {
	m.ID = types.Int64Value(int64(b.ID))
	m.Name = types.StringValue(b.Name)
	m.URL = types.StringValue(b.URL)
}

func (r *remoteBrowserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_remote_browser"
}

func (r *remoteBrowserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A browser `real-browser` monitors can run in instead of the one on the server, " +
			"with the monitor's `remote_browser_id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Remote browser ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"url": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Playwright WebSocket address of the browser, e.g. `ws://chrome.example.com:3000/chrome/playwright`.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *remoteBrowserResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

func (m remoteBrowserModel) browser(id int64) kuma.RemoteBrowser {
	return kuma.RemoteBrowser{ID: kuma.Int(id), Name: m.Name.ValueString(), URL: m.URL.ValueString()}
}

func (r *remoteBrowserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan remoteBrowserModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.SaveRemoteBrowser(ctx, plan.browser(0))
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create remote browser", err)

		return
	}

	plan.set(plan.browser(id))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *remoteBrowserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state remoteBrowserModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	b, err := r.client.GetRemoteBrowser(ctx, state.ID.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		errorDiag(&resp.Diagnostics, "Read remote browser", err)

		return
	}

	state.set(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *remoteBrowserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state remoteBrowserModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.SaveRemoteBrowser(ctx, plan.browser(state.ID.ValueInt64())); err != nil {
		errorDiag(&resp.Diagnostics, "Update remote browser", err)

		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *remoteBrowserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteRemoteBrowser(ctx, id.ValueInt64()); err != nil && !errors.Is(err, kuma.ErrNotFound) {
		errorDiag(&resp.Diagnostics, "Delete remote browser", err)
	}
}

func (r *remoteBrowserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}
