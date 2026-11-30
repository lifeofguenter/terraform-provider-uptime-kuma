package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

// Data sources that look an object up by id or by name, exactly one of
// them.

func idOrName() []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func idAttr(what string) schema.Int64Attribute {
	return schema.Int64Attribute{Optional: true, Computed: true, MarkdownDescription: "ID of the " + what + ". Set this or `name`."}
}

func nameAttr(what string) schema.StringAttribute {
	return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Name of the " + what + ". Set this or `id`. Must match exactly one."}
}

func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
}

// pick returns the one item matching the id or name in the configuration.
func pick[T any](items []T, id types.Int64, name types.String, idOf func(T) int64, nameOf func(T) string, what string, diags *diag.Diagnostics) (T, bool) {
	var (
		zero  T
		found []T
	)

	for _, it := range items {
		if (!id.IsNull() && idOf(it) == id.ValueInt64()) || (!name.IsNull() && nameOf(it) == name.ValueString()) {
			found = append(found, it)
		}
	}

	key := fmt.Sprintf("id %d", id.ValueInt64())
	if id.IsNull() {
		key = fmt.Sprintf("name %q", name.ValueString())
	}

	switch len(found) {
	case 0:
		diags.AddError("No "+what+" found", fmt.Sprintf("No %s has %s.", what, key))

		return zero, false
	case 1:
		return found[0], true
	default:
		diags.AddError("Several "+what+"s found", fmt.Sprintf("%d %ss have %s. Look it up by id.", len(found), what, key))

		return zero, false
	}
}

// Monitor.

type monitorDataSource struct{ base }

func newMonitorDataSource() datasource.DataSource { return &monitorDataSource{} }

type monitorDataModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Active      types.Bool   `tfsdk:"active"`
	Description types.String `tfsdk:"description"`
	URL         types.String `tfsdk:"url"`
	Hostname    types.String `tfsdk:"hostname"`
	Port        types.Int64  `tfsdk:"port"`
	ParentID    types.Int64  `tfsdk:"parent_id"`
	PushToken   types.String `tfsdk:"push_token"`
}

func (d *monitorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (d *monitorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks a monitor up by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id":          idAttr("monitor"),
			"name":        nameAttr("monitor"),
			"type":        computedString("Monitor type."),
			"active":      schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the monitor runs."},
			"description": computedString("Description."),
			"url":         computedString("Address it checks."),
			"hostname":    computedString("Host it checks."),
			"port":        schema.Int64Attribute{Computed: true, MarkdownDescription: "Port it checks."},
			"parent_id":   schema.Int64Attribute{Computed: true, MarkdownDescription: "ID of its group monitor."},
			"push_token":  schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Token of its push URL."},
		},
	}
}

func (d *monitorDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return idOrName()
}

func (d *monitorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req.ProviderData, &resp.Diagnostics)
}

func (d *monitorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m monitorDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)

	if resp.Diagnostics.HasError() {
		return
	}

	monitors, err := d.client.Monitors(ctx)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Read monitors", err)

		return
	}

	found, ok := pick(monitors, m.ID, m.Name, kuma.Monitor.ID,
		func(x kuma.Monitor) string { return x.String("name") }, "monitor", &resp.Diagnostics)
	if !ok {
		return
	}

	// The list leaves sensitive fields out; the monitor itself has them.
	full, err := d.client.GetMonitor(ctx, found.ID())
	if err != nil {
		errorDiag(&resp.Diagnostics, "Read monitor", err)

		return
	}

	var active kuma.Bool
	_ = json.Unmarshal(full["active"], &active)

	m.ID = types.Int64Value(full.ID())
	m.Name = types.StringValue(full.String("name"))
	m.Type = types.StringValue(full.String("type"))
	m.Active = types.BoolValue(bool(active))
	m.Description = nullIfEmpty(full.String("description"))
	m.URL = nullIfEmpty(full.String("url"))
	m.Hostname = nullIfEmpty(full.String("hostname"))
	m.PushToken = nullIfEmpty(full.String("pushToken"))
	m.Port = nullableInt(full["port"])
	m.ParentID = nullableInt(full["parent"])

	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func nullableInt(raw []byte) types.Int64 {
	if len(raw) == 0 || string(raw) == "null" {
		return types.Int64Null()
	}

	var n kuma.Int
	if n.UnmarshalJSON(raw) != nil {
		return types.Int64Null()
	}

	return types.Int64Value(int64(n))
}

// Notification.

type notificationDataSource struct{ base }

func newNotificationDataSource() datasource.DataSource { return &notificationDataSource{} }

type notificationDataModel struct {
	ID        types.Int64  `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Type      types.String `tfsdk:"type"`
	IsDefault types.Bool   `tfsdk:"is_default"`
}

func (d *notificationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification"
}

func (d *notificationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks a notification up by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttr("notification"),
			"name":       nameAttr("notification"),
			"type":       computedString("Notification type."),
			"is_default": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether new monitors get it."},
		},
	}
}

func (d *notificationDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return idOrName()
}

func (d *notificationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req.ProviderData, &resp.Diagnostics)
}

func (d *notificationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m notificationDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)

	if resp.Diagnostics.HasError() {
		return
	}

	list, err := d.client.Notifications(ctx)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Read notifications", err)

		return
	}

	n, ok := pick(list, m.ID, m.Name,
		func(x kuma.Notification) int64 { return x.ID },
		func(x kuma.Notification) string { return x.Name }, "notification", &resp.Diagnostics)
	if !ok {
		return
	}

	m.ID = types.Int64Value(n.ID)
	m.Name = types.StringValue(n.Name)
	m.Type = types.StringValue(n.Type)
	m.IsDefault = types.BoolValue(n.IsDefault)

	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// Tag.

type tagDataSource struct{ base }

func newTagDataSource() datasource.DataSource { return &tagDataSource{} }

func (d *tagDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag"
}

func (d *tagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks a tag up by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id":    idAttr("tag"),
			"name":  nameAttr("tag"),
			"color": computedString("Colour."),
		},
	}
}

func (d *tagDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return idOrName()
}

func (d *tagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req.ProviderData, &resp.Diagnostics)
}

func (d *tagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m tagModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)

	if resp.Diagnostics.HasError() {
		return
	}

	tags, err := d.client.Tags(ctx)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Read tags", err)

		return
	}

	t, ok := pick(tags, m.ID, m.Name,
		func(x kuma.Tag) int64 { return int64(x.ID) },
		func(x kuma.Tag) string { return x.Name }, "tag", &resp.Diagnostics)
	if !ok {
		return
	}

	m.set(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// Docker host.

type dockerHostDataSource struct{ base }

func newDockerHostDataSource() datasource.DataSource { return &dockerHostDataSource{} }

func (d *dockerHostDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_docker_host"
}

func (d *dockerHostDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks a Docker host up by ID or name.",
		Attributes: map[string]schema.Attribute{
			"id":            idAttr("Docker host"),
			"name":          nameAttr("Docker host"),
			"docker_type":   computedString("`socket` or `tcp`."),
			"docker_daemon": computedString("Socket path or address of the daemon."),
		},
	}
}

func (d *dockerHostDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return idOrName()
}

func (d *dockerHostDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req.ProviderData, &resp.Diagnostics)
}

func (d *dockerHostDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m dockerHostModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)

	if resp.Diagnostics.HasError() {
		return
	}

	hosts, err := d.client.DockerHosts(ctx)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Read Docker hosts", err)

		return
	}

	h, ok := pick(hosts, m.ID, m.Name,
		func(x kuma.DockerHost) int64 { return int64(x.ID) },
		func(x kuma.DockerHost) string { return x.Name }, "Docker host", &resp.Diagnostics)
	if !ok {
		return
	}

	m.set(h)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// Status page.

type statusPageDataSource struct{ base }

func newStatusPageDataSource() datasource.DataSource { return &statusPageDataSource{} }

type statusPageDataModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Slug        types.String `tfsdk:"slug"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
}

func (d *statusPageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page"
}

func (d *statusPageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks a status page up by slug.",
		Attributes: map[string]schema.Attribute{
			"slug":        schema.StringAttribute{Required: true, MarkdownDescription: "Slug of the page."},
			"id":          schema.Int64Attribute{Computed: true, MarkdownDescription: "Status page ID."},
			"title":       computedString("Title."),
			"description": computedString("Text under the title."),
		},
	}
}

func (d *statusPageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req.ProviderData, &resp.Diagnostics)
}

func (d *statusPageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m statusPageDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)

	if resp.Diagnostics.HasError() {
		return
	}

	p, _, err := d.client.GetStatusPage(ctx, m.Slug.ValueString())
	if err != nil {
		errorDiag(&resp.Diagnostics, "Read status page", err)

		return
	}

	m.ID = types.Int64Value(int64(p.ID))
	m.Slug = types.StringValue(p.Slug)
	m.Title = types.StringValue(p.Title)
	m.Description = stringPtrValue(p.Description)

	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
