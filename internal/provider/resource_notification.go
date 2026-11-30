package provider

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.ResourceWithConfigure   = (*notificationResource)(nil)
	_ resource.ResourceWithImportState = (*notificationResource)(nil)
)

type notificationResource struct {
	base
}

func newNotificationResource() resource.Resource {
	return &notificationResource{}
}

type notificationModel struct {
	ID            types.Int64  `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Type          types.String `tfsdk:"type"`
	IsDefault     types.Bool   `tfsdk:"is_default"`
	ApplyExisting types.Bool   `tfsdk:"apply_existing"`
	Config        types.String `tfsdk:"config"`
}

func (r *notificationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification"
}

func (r *notificationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A notification: where alerts go, such as Slack, e-mail, Telegram or a webhook. " +
			"Monitors send to it through their `notification_ids`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Notification ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Notification type, as Uptime Kuma names it: `slack`, `discord`, `telegram`, " +
					"`smtp`, `webhook`, `ntfy`, `pushover` and so on.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"is_default": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Turn on for monitors created in the web interface. Defaults to `false`.",
			},
			"apply_existing": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Turn on for every monitor that exists when the notification is saved. " +
					"Monitors managed here then plan to take it off again unless their `notification_ids` have it. Defaults to `false`.",
			},
			"config": schema.StringAttribute{
				Optional:  true,
				Computed:  true,
				Sensitive: true,
				Default:   stringdefault.StaticString("{}"),
				MarkdownDescription: "Settings of the type as a JSON object, under the names Uptime Kuma's notification form uses, " +
					"e.g. `jsonencode({ slackwebhookURL = \"https://hooks.slack.com/...\" })`. Defaults to `{}`.",
				Validators: []validator.String{jsonObjectValidator{}},
			},
		},
	}
}

func (r *notificationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

func (r *notificationResource) save(ctx context.Context, id int64, plan *notificationModel) (int64, error) {
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal([]byte(plan.Config.ValueString()), &cfg); err != nil {
		return 0, err
	}

	return r.client.SaveNotification(ctx, kuma.Notification{
		ID:        id,
		Name:      plan.Name.ValueString(),
		Type:      plan.Type.ValueString(),
		IsDefault: plan.IsDefault.ValueBool(),
		Config:    cfg,
	}, plan.ApplyExisting.ValueBool())
}

func (r *notificationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan notificationModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.save(ctx, 0, &plan)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create notification", err)

		return
	}

	plan.ID = types.Int64Value(id)
	mustExist(r.read(ctx, &plan, &resp.Diagnostics), "notification", &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *notificationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state notificationModel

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

// read fills m from the server and reports whether the notification exists.
func (r *notificationResource) read(ctx context.Context, m *notificationModel, diags interface{ AddError(string, string) }) bool {
	n, err := r.client.GetNotification(ctx, m.ID.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		return false
	}

	if err != nil {
		diags.AddError("Read notification", err.Error())

		return true
	}

	m.Name = types.StringValue(n.Name)
	m.Type = types.StringValue(n.Type)
	m.IsDefault = types.BoolValue(n.IsDefault)

	if m.ApplyExisting.IsNull() || m.ApplyExisting.IsUnknown() {
		m.ApplyExisting = types.BoolValue(false)
	}

	got := mustJSON(n.Config)
	if m.Config.IsNull() || m.Config.IsUnknown() || !jsonEqual(m.Config.ValueString(), got) {
		m.Config = types.StringValue(got)
	}

	return true
}

func (r *notificationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state notificationModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.save(ctx, state.ID.ValueInt64(), &plan); err != nil {
		errorDiag(&resp.Diagnostics, "Update notification", err)

		return
	}

	plan.ID = state.ID
	mustExist(r.read(ctx, &plan, &resp.Diagnostics), "notification", &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *notificationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteNotification(ctx, id.ValueInt64()); err != nil && !errors.Is(err, kuma.ErrNotFound) {
		errorDiag(&resp.Diagnostics, "Delete notification", err)
	}
}

func (r *notificationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}

// jsonObjectValidator accepts only a JSON object.
type jsonObjectValidator struct{}

func (jsonObjectValidator) Description(_ context.Context) string {
	return "must be a JSON object"
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jsonObjectValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(req.ConfigValue.ValueString()), &obj) != nil || obj == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object", "The value must be a JSON object.")
	}
}
