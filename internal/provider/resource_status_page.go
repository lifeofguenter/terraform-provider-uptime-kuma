package provider

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.ResourceWithConfigure      = (*statusPageResource)(nil)
	_ resource.ResourceWithImportState    = (*statusPageResource)(nil)
	_ resource.ResourceWithValidateConfig = (*statusPageResource)(nil)
)

var (
	iconPattern     = regexp.MustCompile(`^(/|https?://)\S*$`)
	hostNamePattern = regexp.MustCompile(`^\S+$`)
)

// The slugs Uptime Kuma accepts; it stores them in lower case.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type statusPageResource struct {
	base
}

func newStatusPageResource() resource.Resource {
	return &statusPageResource{}
}

type statusPageModel struct {
	ID                    types.Int64  `tfsdk:"id"`
	Slug                  types.String `tfsdk:"slug"`
	Title                 types.String `tfsdk:"title"`
	Description           types.String `tfsdk:"description"`
	Icon                  types.String `tfsdk:"icon"`
	Theme                 types.String `tfsdk:"theme"`
	AutoRefreshInterval   types.Int64  `tfsdk:"auto_refresh_interval"`
	ShowTags              types.Bool   `tfsdk:"show_tags"`
	ShowPoweredBy         types.Bool   `tfsdk:"show_powered_by"`
	ShowCertificateExpiry types.Bool   `tfsdk:"show_certificate_expiry"`
	ShowOnlyLastHeartbeat types.Bool   `tfsdk:"show_only_last_heartbeat"`
	DomainNames           types.Set    `tfsdk:"domain_names"`
	CustomCSS             types.String `tfsdk:"custom_css"`
	FooterText            types.String `tfsdk:"footer_text"`
	AnalyticsType         types.String `tfsdk:"analytics_type"`
	AnalyticsID           types.String `tfsdk:"analytics_id"`
	AnalyticsScriptURL    types.String `tfsdk:"analytics_script_url"`
	RSSTitle              types.String `tfsdk:"rss_title"`
	Groups                types.List   `tfsdk:"groups"`
}

var statusPageMonitorType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":       types.Int64Type,
	"send_url": types.BoolType,
	"url":      types.StringType,
}}

var statusPageGroupType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":     types.StringType,
	"monitors": types.ListType{ElemType: statusPageMonitorType},
}}

func (r *statusPageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page"
}

func (r *statusPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	optionalText := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: desc,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}

	flag := func(desc string, def bool) schema.BoolAttribute {
		return schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(def),
			MarkdownDescription: desc,
		}
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "A public status page at `/status/<slug>`, showing groups of monitors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Status page ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Path of the page: lower case letters, digits and single dashes.",
				Validators:          []validator.String{stringvalidator.RegexMatches(slugPattern, "must be lower case letters, digits and single dashes")},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Title.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": optionalText("Text under the title."),
			"icon": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("/icon.svg"),
				MarkdownDescription: "Address of the logo: a path on the instance or an `http(s)` URL. Defaults to `/icon.svg`, Uptime Kuma's own.",
				Validators:          []validator.String{stringvalidator.RegexMatches(iconPattern, "must be a path starting with / or an http(s) URL")},
			},
			"theme": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("auto"),
				MarkdownDescription: "Colour scheme: `" + strings.Join(kuma.StatusPageThemes, "`, `") + "`. Defaults to `auto`.",
				Validators:          []validator.String{stringvalidator.OneOf(kuma.StatusPageThemes...)},
			},
			"auto_refresh_interval": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(300),
				MarkdownDescription: "Seconds between reloads of the page in the browser. `0` turns reloading off. Defaults to `300`.",
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
			},
			"show_tags":                flag("Show the monitors' tags. Defaults to `false`.", false),
			"show_powered_by":          flag("Show \"Powered by Uptime Kuma\". Defaults to `true`.", true),
			"show_certificate_expiry":  flag("Show when the monitors' TLS certificates expire. Defaults to `false`.", false),
			"show_only_last_heartbeat": flag("Show only the latest check of each monitor instead of the history bar. Defaults to `false`.", false),
			"domain_names": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(stringSet(nil)),
				MarkdownDescription: "Host names that serve this page at their root. A name moves here from any other page that has it.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(hostNamePattern, "must be a host name")),
				},
			},
			"custom_css":           optionalText("CSS added to the page."),
			"footer_text":          optionalText("Text at the bottom of the page, in Markdown."),
			"analytics_type":       schema.StringAttribute{Optional: true, MarkdownDescription: "Analytics service: `" + strings.Join(kuma.StatusPageAnalyticsTypes, "`, `") + "`.", Validators: []validator.String{stringvalidator.OneOf(kuma.StatusPageAnalyticsTypes...)}},
			"analytics_id":         optionalText("Site or tracking ID at the analytics service."),
			"analytics_script_url": optionalText("Address of the analytics script, for self-hosted services."),
			"rss_title":            optionalText("Title of the page's RSS feed."),
			"groups": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				Default:             listdefault.StaticValue(types.ListValueMust(statusPageGroupType, nil)),
				MarkdownDescription: "Sections of monitors, in the order shown.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Heading of the section.",
							Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"monitors": schema.ListNestedAttribute{
							Required:            true,
							MarkdownDescription: "Monitors in the section, in the order shown.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.Int64Attribute{
										Required:            true,
										MarkdownDescription: "Monitor ID.",
									},
									"send_url": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             booldefault.StaticBool(false),
										MarkdownDescription: "Link the monitor's name, to `url` or else to the address it checks. Defaults to `false`.",
									},
									"url": schema.StringAttribute{
										Optional:            true,
										MarkdownDescription: "Address the name links to instead of the one the monitor checks. Needs `send_url`. An import reads a link to the monitor's own address as no `url`.",
										Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *statusPageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

type statusPageGroupModel struct {
	Name     types.String `tfsdk:"name"`
	Monitors types.List   `tfsdk:"monitors"`
}

type statusPageMonitorModel struct {
	ID      types.Int64  `tfsdk:"id"`
	SendURL types.Bool   `tfsdk:"send_url"`
	URL     types.String `tfsdk:"url"`
}

func (r *statusPageResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var groups types.List

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("groups"), &groups)...)

	if groups.IsNull() || groups.IsUnknown() {
		return
	}

	var gs []statusPageGroupModel
	if groups.ElementsAs(ctx, &gs, false).HasError() {
		return
	}

	for i, g := range gs {
		var ms []statusPageMonitorModel
		if g.Monitors.IsUnknown() || g.Monitors.ElementsAs(ctx, &ms, false).HasError() {
			continue
		}

		for j, m := range ms {
			if !m.URL.IsNull() && !m.URL.IsUnknown() && !m.SendURL.IsUnknown() && !m.SendURL.ValueBool() {
				resp.Diagnostics.AddAttributeError(
					path.Root("groups").AtListIndex(i).AtName("monitors").AtListIndex(j).AtName("url"),
					"url needs send_url",
					"Set send_url = true for the name to link to url.")
			}
		}
	}
}

func (m statusPageModel) request(ctx context.Context, diags *diag.Diagnostics) (kuma.StatusPage, []kuma.StatusPageGroup) {
	p := kuma.StatusPage{
		Slug:                  m.Slug.ValueString(),
		Title:                 m.Title.ValueString(),
		Description:           stringPtr(m.Description),
		Icon:                  m.Icon.ValueString(),
		Theme:                 m.Theme.ValueString(),
		AutoRefreshInterval:   kuma.Int(m.AutoRefreshInterval.ValueInt64()),
		ShowTags:              kuma.Bool(m.ShowTags.ValueBool()),
		ShowPoweredBy:         kuma.Bool(m.ShowPoweredBy.ValueBool()),
		ShowCertificateExpiry: kuma.Bool(m.ShowCertificateExpiry.ValueBool()),
		ShowOnlyLastHeartbeat: kuma.Bool(m.ShowOnlyLastHeartbeat.ValueBool()),
		DomainNameList:        stringValues(ctx, m.DomainNames, diags),
		CustomCSS:             stringPtr(m.CustomCSS),
		FooterText:            stringPtr(m.FooterText),
		AnalyticsType:         stringPtr(m.AnalyticsType),
		AnalyticsID:           stringPtr(m.AnalyticsID),
		AnalyticsScriptURL:    stringPtr(m.AnalyticsScriptURL),
		RSSTitle:              stringPtr(m.RSSTitle),
	}

	var groups []statusPageGroupModel
	if !m.Groups.IsNull() && !m.Groups.IsUnknown() {
		diags.Append(m.Groups.ElementsAs(ctx, &groups, false)...)
	}

	out := make([]kuma.StatusPageGroup, 0, len(groups))

	for _, g := range groups {
		var monitors []statusPageMonitorModel

		diags.Append(g.Monitors.ElementsAs(ctx, &monitors, false)...)

		kg := kuma.StatusPageGroup{Name: g.Name.ValueString(), Monitors: []kuma.StatusPageMonitor{}}
		for _, mon := range monitors {
			kg.Monitors = append(kg.Monitors, kuma.StatusPageMonitor{
				ID:      kuma.Int(mon.ID.ValueInt64()),
				SendURL: kuma.Bool(mon.SendURL.ValueBool()),
				URL:     stringPtr(mon.URL),
			})
		}

		out = append(out, kg)
	}

	return p, out
}

func (m *statusPageModel) set(ctx context.Context, p kuma.StatusPage, groups []kuma.StatusPageGroup) {
	// The configured link of each monitor, for when it is the monitor's own
	// address and the page's data cannot tell the two apart.
	priorURL := map[int64]string{}

	var prior []statusPageGroupModel
	if !m.Groups.IsNull() && !m.Groups.IsUnknown() && !m.Groups.ElementsAs(ctx, &prior, false).HasError() {
		for _, g := range prior {
			var ms []statusPageMonitorModel
			if !g.Monitors.IsUnknown() && !g.Monitors.ElementsAs(ctx, &ms, false).HasError() {
				for _, mon := range ms {
					if !mon.URL.IsNull() && !mon.URL.IsUnknown() {
						priorURL[mon.ID.ValueInt64()] = mon.URL.ValueString()
					}
				}
			}
		}
	}

	m.ID = types.Int64Value(int64(p.ID))
	m.Slug = types.StringValue(p.Slug)
	m.Title = types.StringValue(p.Title)
	m.Description = stringPtrValue(p.Description)
	m.Icon = types.StringValue(p.Icon)
	m.Theme = types.StringValue(p.Theme)
	m.AutoRefreshInterval = types.Int64Value(int64(p.AutoRefreshInterval))
	m.ShowTags = types.BoolValue(bool(p.ShowTags))
	m.ShowPoweredBy = types.BoolValue(bool(p.ShowPoweredBy))
	m.ShowCertificateExpiry = types.BoolValue(bool(p.ShowCertificateExpiry))
	m.ShowOnlyLastHeartbeat = types.BoolValue(bool(p.ShowOnlyLastHeartbeat))
	m.DomainNames = stringSet(p.DomainNameList)
	m.CustomCSS = stringPtrValue(p.CustomCSS)
	m.FooterText = stringPtrValue(p.FooterText)
	m.AnalyticsType = stringPtrValue(p.AnalyticsType)
	m.AnalyticsID = stringPtrValue(p.AnalyticsID)
	m.AnalyticsScriptURL = stringPtrValue(p.AnalyticsScriptURL)
	m.RSSTitle = stringPtrValue(p.RSSTitle)

	groupValues := make([]attr.Value, 0, len(groups))

	for _, g := range groups {
		monitors := make([]attr.Value, 0, len(g.Monitors))
		for _, mon := range g.Monitors {
			url := types.StringNull()

			if mon.SendURL && mon.URL != nil && *mon.URL != "" {
				switch {
				case *mon.URL != mon.OwnURL:
					url = types.StringValue(*mon.URL)
				case priorURL[int64(mon.ID)] == *mon.URL:
					url = types.StringValue(*mon.URL)
				}
			}

			monitors = append(monitors, types.ObjectValueMust(statusPageMonitorType.AttrTypes, map[string]attr.Value{
				"id":       types.Int64Value(int64(mon.ID)),
				"send_url": types.BoolValue(bool(mon.SendURL)),
				"url":      url,
			}))
		}

		groupValues = append(groupValues, types.ObjectValueMust(statusPageGroupType.AttrTypes, map[string]attr.Value{
			"name":     types.StringValue(g.Name),
			"monitors": types.ListValueMust(statusPageMonitorType, monitors),
		}))
	}

	m.Groups = types.ListValueMust(statusPageGroupType, groupValues)
}

func (r *statusPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan statusPageModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	p, groups := plan.request(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.AddStatusPage(ctx, p.Title, p.Slug); err != nil {
		errorDiag(&resp.Diagnostics, "Create status page", err)

		return
	}

	// Saved before the rest, so a failure below leaves the page in the state
	// to be fixed or destroyed.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), p.Slug)...)

	if err := r.client.SaveStatusPage(ctx, p.Slug, p, groups); err != nil {
		errorDiag(&resp.Diagnostics, "Create status page", err)

		return
	}

	r.readInto(ctx, p.Slug, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *statusPageResource) readInto(ctx context.Context, slug string, m *statusPageModel, diags *diag.Diagnostics) {
	p, groups, err := r.client.GetStatusPage(ctx, slug)
	if err != nil {
		errorDiag(diags, "Read status page", err)

		return
	}

	m.set(ctx, p, groups)
}

func (r *statusPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state statusPageModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	p, groups, err := r.client.GetStatusPage(ctx, state.Slug.ValueString())
	if errors.Is(err, kuma.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		errorDiag(&resp.Diagnostics, "Read status page", err)

		return
	}

	state.set(ctx, p, groups)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *statusPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state statusPageModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	p, groups := plan.request(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.SaveStatusPage(ctx, state.Slug.ValueString(), p, groups); err != nil {
		errorDiag(&resp.Diagnostics, "Update status page", err)

		return
	}

	r.readInto(ctx, p.Slug, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *statusPageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var slug types.String

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("slug"), &slug)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteStatusPage(ctx, slug.ValueString()); err != nil && !errors.Is(err, kuma.ErrNotFound) {
		errorDiag(&resp.Diagnostics, "Delete status page", err)
	}
}

// ImportState takes the page's slug.
func (r *statusPageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), req.ID)...)
}
