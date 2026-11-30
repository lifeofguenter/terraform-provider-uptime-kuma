package provider

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.Resource                   = (*monitorResource)(nil)
	_ resource.ResourceWithConfigure      = (*monitorResource)(nil)
	_ resource.ResourceWithImportState    = (*monitorResource)(nil)
	_ resource.ResourceWithValidateConfig = (*monitorResource)(nil)
)

// MonitorTypes are the monitor types Uptime Kuma 2 offers.
var MonitorTypes = []string{
	"dns", "docker", "gamedig", "globalping", "group", "grpc-keyword", "http", "json-query", "kafka-producer",
	"keyword", "manual", "mongodb", "mqtt", "mysql", "ntp", "oracledb", "ping", "pm2", "port", "postgres",
	"push", "rabbitmq", "radius", "real-browser", "redis", "sftp", "sip-options", "smtp", "snmp", "sqlserver",
	"steam", "system-service", "tailscale-ping", "websocket-upgrade",
}

// The length of the push token Uptime Kuma's web interface generates.
const pushTokenLength = 32

type monitorResource struct {
	base
}

func newMonitorResource() resource.Resource {
	return &monitorResource{}
}

var monitorTagType = map[string]attr.Type{
	"tag_id": types.Int64Type,
	"value":  types.StringType,
}

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Monitor ID.",
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Name shown on the dashboard and in notifications.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"type": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Monitor type: `" + strings.Join(MonitorTypes, "`, `") + "`.",
			Validators:          []validator.String{stringvalidator.OneOf(MonitorTypes...)},
		},
		"active": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(true),
			MarkdownDescription: "Whether the monitor runs. `false` pauses it. A monitor in a paused group does not run either, whatever this says. Defaults to `true`.",
		},
		"notification_ids": schema.SetAttribute{
			ElementType:         types.Int64Type,
			Optional:            true,
			Computed:            true,
			Default:             setdefault.StaticValue(int64Set(nil)),
			MarkdownDescription: "IDs of the notifications to send alerts to.",
		},
		"tags": schema.SetNestedAttribute{
			Optional:            true,
			Computed:            true,
			Default:             setdefault.StaticValue(types.SetValueMust(types.ObjectType{AttrTypes: monitorTagType}, nil)),
			MarkdownDescription: "Tags on the monitor. A tag can be on a monitor several times with different values.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"tag_id": schema.Int64Attribute{
						Required:            true,
						MarkdownDescription: "ID of the tag.",
					},
					"value": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Value shown with the tag.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
			},
		},
		"push_token": schema.StringAttribute{
			Optional:  true,
			Computed:  true,
			Sensitive: true,
			MarkdownDescription: "Token of the push URL `/api/push/<token>` (`push`). Generated when not set. " +
				"Uptime Kuma's own tokens are 32 characters.",
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers: []planmodifier.String{pushTokenPlan{}},
		},
	}

	for _, f := range monitorFields {
		attrs[f.attr] = f.schemaAttribute()
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "A monitor: one check Uptime Kuma runs on an interval. " +
			"Each `type` reads its own settings; the others keep their defaults.",
		Attributes: attrs,
	}
}

func (r *monitorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var (
		typ     types.String
		timeout types.Float64
	)

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &typ)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("timeout"), &timeout)...)

	// The server rounds a ping monitor's timeout to whole seconds.
	if typ.ValueString() == "ping" && !timeout.IsNull() && !timeout.IsUnknown() && timeout.ValueFloat64() != math.Trunc(timeout.ValueFloat64()) {
		resp.Diagnostics.AddAttributeError(path.Root("timeout"), "Whole seconds only",
			"A ping monitor's timeout is whole seconds.")
	}
}

func (r *monitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

type monitorTag struct {
	TagID int64
	Value string
}

// monitorExtras are the attributes the field table does not cover.
type monitorExtras struct {
	ID              types.Int64  `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Type            types.String `tfsdk:"type"`
	Active          types.Bool   `tfsdk:"active"`
	NotificationIDs types.Set    `tfsdk:"notification_ids"`
	Tags            types.Set    `tfsdk:"tags"`
	PushToken       types.String `tfsdk:"push_token"`
}

func getExtras(ctx context.Context, g stateGetter, diags *diag.Diagnostics) monitorExtras {
	var e monitorExtras

	for name, target := range map[string]any{
		"id": &e.ID, "name": &e.Name, "type": &e.Type, "active": &e.Active,
		"notification_ids": &e.NotificationIDs, "tags": &e.Tags, "push_token": &e.PushToken,
	} {
		diags.Append(g.GetAttribute(ctx, path.Root(name), target)...)
	}

	return e
}

func (e monitorExtras) tags(ctx context.Context, diags *diag.Diagnostics) []monitorTag {
	if e.Tags.IsNull() || e.Tags.IsUnknown() {
		return nil
	}

	var raw []struct {
		TagID types.Int64  `tfsdk:"tag_id"`
		Value types.String `tfsdk:"value"`
	}

	diags.Append(e.Tags.ElementsAs(ctx, &raw, false)...)

	out := make([]monitorTag, 0, len(raw))
	for _, t := range raw {
		out = append(out, monitorTag{TagID: t.TagID.ValueInt64(), Value: t.Value.ValueString()})
	}

	return out
}

func (r *monitorResource) request(ctx context.Context, plan tfsdk.Plan, e monitorExtras, diags *diag.Diagnostics) map[string]any {
	fields := requestFields(ctx, plan, diags)
	fields["name"] = e.Name.ValueString()
	fields["type"] = e.Type.ValueString()
	fields["notificationIDList"] = kuma.NotificationIDList(int64Values(ctx, e.NotificationIDs, diags))

	if !e.PushToken.IsNull() && !e.PushToken.IsUnknown() {
		fields["pushToken"] = e.PushToken.ValueString()
	} else if e.Type.ValueString() == "push" {
		token, err := randomToken(pushTokenLength)
		if err != nil {
			errorDiag(diags, "Generate push token", err)
		}

		fields["pushToken"] = token
	}

	return fields
}

func (r *monitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	e := getExtras(ctx, req.Plan, &resp.Diagnostics)
	fields := r.request(ctx, req.Plan, e, &resp.Diagnostics)
	tags := e.tags(ctx, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	fields["active"] = e.Active.ValueBool()

	id, err := r.client.AddMonitor(ctx, fields)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create monitor", err)

		return
	}

	// Saved before the rest, so a failure below leaves the monitor in the
	// state to be fixed or destroyed.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

	if err := r.syncTags(ctx, id, nil, tags); err != nil {
		errorDiag(&resp.Diagnostics, "Tag monitor", err)

		return
	}

	r.read(ctx, id, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	m, err := r.client.GetMonitor(ctx, id.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		errorDiag(&resp.Diagnostics, "Read monitor", err)

		return
	}

	writeMonitor(ctx, m, req.State, &resp.State, &resp.Diagnostics)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := getExtras(ctx, req.Plan, &resp.Diagnostics)
	prior := getExtras(ctx, req.State, &resp.Diagnostics)
	fields := r.request(ctx, req.Plan, plan, &resp.Diagnostics)
	want := plan.tags(ctx, &resp.Diagnostics)
	had := prior.tags(ctx, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	id := prior.ID.ValueInt64()

	if err := r.client.EditMonitor(ctx, id, fields); err != nil {
		errorDiag(&resp.Diagnostics, "Update monitor", err)

		return
	}

	if err := r.syncTags(ctx, id, had, want); err != nil {
		errorDiag(&resp.Diagnostics, "Tag monitor", err)

		return
	}

	if !plan.Active.Equal(prior.Active) {
		var err error
		if plan.Active.ValueBool() {
			err = r.client.ResumeMonitor(ctx, id)
		} else {
			err = r.client.PauseMonitor(ctx, id)
		}

		if err != nil {
			errorDiag(&resp.Diagnostics, "Update monitor", err)

			return
		}
	}

	r.read(ctx, id, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteMonitor(ctx, id.ValueInt64()); err != nil && !errors.Is(err, kuma.ErrNotFound) {
		errorDiag(&resp.Diagnostics, "Delete monitor", err)
	}
}

func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}

// read sets the state from the server's copy of the monitor.
func (r *monitorResource) read(ctx context.Context, id int64, prior stateGetter, state *tfsdk.State, diags *diag.Diagnostics) {
	m, err := r.client.GetMonitor(ctx, id)
	if err != nil {
		errorDiag(diags, "Read monitor", err)

		return
	}

	writeMonitor(ctx, m, prior, state, diags)
}

func writeMonitor(ctx context.Context, m kuma.Monitor, prior stateGetter, state *tfsdk.State, diags *diag.Diagnostics) {
	var active, forceInactive kuma.Bool
	_ = active.UnmarshalJSON(nonEmpty(m["active"]))
	_ = forceInactive.UnmarshalJSON(nonEmpty(m["forceInactive"]))

	// The server reports a monitor in a paused group as inactive, whatever
	// its own setting: keep the setting.
	if forceInactive {
		var p types.Bool
		if !prior.GetAttribute(ctx, path.Root("active"), &p).HasError() && !p.IsNull() && !p.IsUnknown() {
			active = kuma.Bool(p.ValueBool())
		}
	}

	ids := m.NotificationIDs()
	slices.Sort(ids)

	tagElems := make([]attr.Value, 0)
	for _, t := range m.Tags() {
		tagElems = append(tagElems, types.ObjectValueMust(monitorTagType, map[string]attr.Value{
			"tag_id": types.Int64Value(int64(t.TagID)),
			"value":  nullIfEmpty(t.Value),
		}))
	}

	for name, v := range map[string]attr.Value{
		"id":               types.Int64Value(m.ID()),
		"name":             types.StringValue(m.String("name")),
		"type":             types.StringValue(m.String("type")),
		"active":           types.BoolValue(bool(active)),
		"notification_ids": int64Set(ids),
		"tags":             types.SetValueMust(types.ObjectType{AttrTypes: monitorTagType}, tagElems),
		"push_token":       nullIfEmpty(m.String("pushToken")),
	} {
		diags.Append(state.SetAttribute(ctx, path.Root(name), v)...)
	}

	writeFields(ctx, m, prior, state, diags)
}

func nonEmpty(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("null")
	}

	return raw
}

// syncTags adds and removes tags so the monitor carries exactly want.
func (r *monitorResource) syncTags(ctx context.Context, id int64, had, want []monitorTag) error {
	for _, t := range had {
		if !slices.Contains(want, t) {
			if err := r.client.DeleteMonitorTag(ctx, t.TagID, id, t.Value); err != nil {
				return err
			}
		}
	}

	for _, t := range want {
		if !slices.Contains(had, t) {
			if err := r.client.AddMonitorTag(ctx, t.TagID, id, t.Value); err != nil {
				return err
			}
		}
	}

	return nil
}

const tokenAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	limit := big.NewInt(int64(len(tokenAlphabet)))

	for i := range b {
		k, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("random token: %w", err)
		}

		b[i] = tokenAlphabet[k.Int64()]
	}

	return string(b), nil
}

// pushTokenPlan keeps the token a monitor has, and plans a new one for a
// push monitor that has none.
type pushTokenPlan struct{}

func (pushTokenPlan) Description(_ context.Context) string {
	return "Keeps the existing push token; a push monitor without one gets a new token."
}

func (m pushTokenPlan) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (pushTokenPlan) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var typ types.String

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("type"), &typ)...)

	switch {
	case req.State.Raw.IsNull():
		// Created: the server's value is only known after apply.
		resp.PlanValue = types.StringUnknown()
	case !req.StateValue.IsNull():
		resp.PlanValue = req.StateValue
	case typ.ValueString() == "push":
		resp.PlanValue = types.StringUnknown()
	default:
		resp.PlanValue = types.StringNull()
	}
}
