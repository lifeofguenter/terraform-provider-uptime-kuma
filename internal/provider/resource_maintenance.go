package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

var (
	_ resource.ResourceWithConfigure      = (*maintenanceResource)(nil)
	_ resource.ResourceWithImportState    = (*maintenanceResource)(nil)
	_ resource.ResourceWithValidateConfig = (*maintenanceResource)(nil)
)

var timeOfDayPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// lastDay2 to lastDay4 are in the web interface, but the server cannot
// schedule them.
var dayOfMonthPattern = regexp.MustCompile(`^([1-9]|[12][0-9]|3[01]|lastDay1)$`)

type maintenanceResource struct {
	base
}

func newMaintenanceResource() resource.Resource {
	return &maintenanceResource{}
}

type maintenanceModel struct {
	ID              types.Int64       `tfsdk:"id"`
	Title           types.String      `tfsdk:"title"`
	Description     types.String      `tfsdk:"description"`
	Strategy        types.String      `tfsdk:"strategy"`
	Active          types.Bool        `tfsdk:"active"`
	StartDate       timetypes.RFC3339 `tfsdk:"start_date"`
	EndDate         timetypes.RFC3339 `tfsdk:"end_date"`
	StartTime       types.String      `tfsdk:"start_time"`
	EndTime         types.String      `tfsdk:"end_time"`
	IntervalDay     types.Int64       `tfsdk:"interval_day"`
	Weekdays        types.Set         `tfsdk:"weekdays"`
	DaysOfMonth     types.Set         `tfsdk:"days_of_month"`
	Cron            types.String      `tfsdk:"cron"`
	DurationMinutes types.Int64       `tfsdk:"duration_minutes"`
	Timezone        types.String      `tfsdk:"timezone"`
	MonitorIDs      types.Set         `tfsdk:"monitor_ids"`
	StatusPageIDs   types.Set         `tfsdk:"status_page_ids"`
	Status          types.String      `tfsdk:"status"`
}

func (r *maintenanceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_maintenance"
}

func (r *maintenanceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A maintenance window: while it runs, its monitors report maintenance instead of down, " +
			"and its status pages show it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Maintenance ID.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Title.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Description, shown on status pages.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"strategy": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "When it runs: `manual` (while `active`), `single` (once, from `start_date` to `end_date`), " +
					"`recurring-interval` (every `interval_day` days), `recurring-weekday` (on `weekdays`), " +
					"`recurring-day-of-month` (on `days_of_month`), each from `start_time` to `end_time`, " +
					"or `cron` (at `cron`, for `duration_minutes`).",
				Validators: []validator.String{stringvalidator.OneOf(kuma.MaintenanceStrategies...)},
			},
			"active": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the maintenance is on. `false` pauses it. Defaults to `true`.",
			},
			"start_date": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Optional:            true,
				MarkdownDescription: "Start, as an RFC 3339 timestamp: of the window for `single`, of the schedule for the others.",
			},
			"end_date": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Optional:            true,
				MarkdownDescription: "End, as an RFC 3339 timestamp: of the window for `single`, of the schedule for the others.",
			},
			"start_time": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Daily start as `HH:MM` in `timezone` (`recurring-*`).",
				Validators:          []validator.String{stringvalidator.RegexMatches(timeOfDayPattern, "must be HH:MM")},
			},
			"end_time": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Daily end as `HH:MM` in `timezone` (`recurring-*`).",
				Validators:          []validator.String{stringvalidator.RegexMatches(timeOfDayPattern, "must be HH:MM")},
			},
			"interval_day": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Days between windows (`recurring-interval`).",
				Validators:          []validator.Int64{int64validator.Between(1, 3650)},
			},
			"weekdays": schema.SetAttribute{
				ElementType:         types.Int64Type,
				Optional:            true,
				MarkdownDescription: "Days of the week, `0` for Sunday to `6` for Saturday (`recurring-weekday`).",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueInt64sAre(int64validator.Between(0, 6)),
				},
			},
			"days_of_month": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Days of the month, `1` to `31`, or `lastDay1` for the last day (`recurring-day-of-month`).",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(dayOfMonthPattern, "must be 1 to 31 or lastDay1")),
				},
			},
			"cron": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Cron expression of the start of each window (`cron`).",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"duration_minutes": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Length of each window in minutes (`cron`).",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"timezone": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("UTC"),
				MarkdownDescription: "Time zone of `start_time`, `end_time` and `cron`: an IANA name such as `Europe/Berlin`, " +
					"or `SAME_AS_SERVER`. Defaults to `UTC`.",
				Validators: []validator.String{timezoneValidator{}},
			},
			"monitor_ids": schema.SetAttribute{
				ElementType:         types.Int64Type,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(int64Set(nil)),
				MarkdownDescription: "IDs of the monitors in maintenance.",
			},
			"status_page_ids": schema.SetAttribute{
				ElementType:         types.Int64Type,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(int64Set(nil)),
				MarkdownDescription: "IDs of the status pages that show the maintenance.",
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`scheduled`, `under-maintenance`, `ended`, `inactive` or `unknown`.",
			},
		},
	}
}

func (r *maintenanceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req.ProviderData, &resp.Diagnostics)
}

// Which attributes each strategy reads. The others must stay unset: the
// server ignores them and would not give them back.
var maintenanceAttrs = map[string][]string{
	"manual":                 {},
	"single":                 {"start_date", "end_date"},
	"recurring-interval":     {"start_date", "end_date", "start_time", "end_time", "interval_day"},
	"recurring-weekday":      {"start_date", "end_date", "start_time", "end_time", "weekdays"},
	"recurring-day-of-month": {"start_date", "end_date", "start_time", "end_time", "days_of_month"},
	"cron":                   {"start_date", "end_date", "cron", "duration_minutes"},
}

var maintenanceRequired = map[string][]string{
	"single":                 {"start_date", "end_date"},
	"recurring-interval":     {"start_time", "end_time", "interval_day"},
	"recurring-weekday":      {"start_time", "end_time", "weekdays"},
	"recurring-day-of-month": {"start_time", "end_time", "days_of_month"},
	"cron":                   {"cron", "duration_minutes"},
}

func (r *maintenanceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg maintenanceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)

	if resp.Diagnostics.HasError() || cfg.Strategy.IsUnknown() || cfg.Strategy.IsNull() {
		return
	}

	strategy := cfg.Strategy.ValueString()
	set := map[string]bool{
		"start_date":       !cfg.StartDate.IsNull(),
		"end_date":         !cfg.EndDate.IsNull(),
		"start_time":       !cfg.StartTime.IsNull(),
		"end_time":         !cfg.EndTime.IsNull(),
		"interval_day":     !cfg.IntervalDay.IsNull(),
		"weekdays":         !cfg.Weekdays.IsNull(),
		"days_of_month":    !cfg.DaysOfMonth.IsNull(),
		"cron":             !cfg.Cron.IsNull(),
		"duration_minutes": !cfg.DurationMinutes.IsNull(),
	}

	for _, name := range slices.Sorted(maps.Keys(set)) {
		if set[name] && !slices.Contains(maintenanceAttrs[strategy], name) {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Not used by this strategy",
				fmt.Sprintf("%s is not used by strategy %q. Remove it.", name, strategy))
		}
	}

	for _, name := range maintenanceRequired[strategy] {
		if !set[name] {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing "+name,
				fmt.Sprintf("Strategy %q needs %s.", strategy, name))
		}
	}
}

// planned reads the plan and turns it into what the server takes.
func (r *maintenanceResource) planned(ctx context.Context, p tfsdk.Plan, diags *diag.Diagnostics) (maintenanceModel, kuma.Maintenance, bool) {
	var plan maintenanceModel

	diags.Append(p.Get(ctx, &plan)...)

	if diags.HasError() {
		return plan, kuma.Maintenance{}, false
	}

	loc, err := r.client.Location(ctx, plan.Timezone.ValueString())
	if err != nil {
		errorDiag(diags, "Time zone", err)

		return plan, kuma.Maintenance{}, false
	}

	return plan, request(ctx, plan, loc, diags), !diags.HasError()
}

func request(ctx context.Context, plan maintenanceModel, loc *time.Location, diags *diag.Diagnostics) kuma.Maintenance {
	m := kuma.Maintenance{
		Title:           plan.Title.ValueString(),
		Description:     plan.Description.ValueString(),
		Strategy:        plan.Strategy.ValueString(),
		Active:          kuma.Bool(plan.Active.ValueBool()),
		IntervalDay:     1,
		DateRange:       []*string{nil, nil},
		TimeRange:       []kuma.TimeOfDay{{}, {}},
		Weekdays:        []kuma.Int{},
		DaysOfMonth:     []kuma.DayOfMonth{},
		DurationMinutes: 60,
		TimezoneOption:  plan.Timezone.ValueString(),
	}

	for i, d := range []timetypes.RFC3339{plan.StartDate, plan.EndDate} {
		if d.IsNull() || d.IsUnknown() {
			continue
		}

		t, dd := d.ValueRFC3339Time()
		diags.Append(dd...)

		s := kuma.FormatLocalTime(t, loc)
		m.DateRange[i] = &s
	}

	for i, v := range []types.String{plan.StartTime, plan.EndTime} {
		if v.IsNull() || v.IsUnknown() {
			continue
		}

		h, mm, _ := strings.Cut(v.ValueString(), ":")
		hours, _ := strconv.Atoi(h)
		minutes, _ := strconv.Atoi(mm)
		m.TimeRange[i] = kuma.TimeOfDay{Hours: kuma.Int(hours), Minutes: kuma.Int(minutes)}
	}

	if !plan.IntervalDay.IsNull() && !plan.IntervalDay.IsUnknown() {
		m.IntervalDay = kuma.Int(plan.IntervalDay.ValueInt64())
	}

	for _, d := range int64Values(ctx, plan.Weekdays, diags) {
		m.Weekdays = append(m.Weekdays, kuma.Int(d))
	}

	for _, d := range stringValues(ctx, plan.DaysOfMonth, diags) {
		m.DaysOfMonth = append(m.DaysOfMonth, kuma.DayOfMonth(d))
	}

	m.Cron = plan.Cron.ValueString()

	if !plan.DurationMinutes.IsNull() && !plan.DurationMinutes.IsUnknown() {
		m.DurationMinutes = kuma.Int(plan.DurationMinutes.ValueInt64())
	}

	return m
}

func (r *maintenanceResource) setLinks(ctx context.Context, id int64, plan maintenanceModel, diags *diag.Diagnostics) {
	if err := r.client.SetMaintenanceMonitors(ctx, id, int64Values(ctx, plan.MonitorIDs, diags)); err != nil {
		errorDiag(diags, "Set maintenance monitors", err)

		return
	}

	if err := r.client.SetMaintenanceStatusPages(ctx, id, int64Values(ctx, plan.StatusPageIDs, diags)); err != nil {
		errorDiag(diags, "Set maintenance status pages", err)
	}
}

func (r *maintenanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan, m, ok := r.planned(ctx, req.Plan, &resp.Diagnostics)
	if !ok {
		return
	}

	id, err := r.client.AddMaintenance(ctx, m)
	if err != nil {
		errorDiag(&resp.Diagnostics, "Create maintenance", err)

		return
	}

	plan.ID = types.Int64Value(id)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

	if !plan.Active.ValueBool() {
		// A new maintenance starts running; pausing stops its schedule.
		if err := r.client.PauseMaintenance(ctx, id); err != nil {
			errorDiag(&resp.Diagnostics, "Pause maintenance", err)

			return
		}
	}

	r.setLinks(ctx, id, plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	mustExist(r.read(ctx, &plan, &resp.Diagnostics), "maintenance", &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *maintenanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state maintenanceModel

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

// read fills m from the server and reports whether the maintenance exists.
func (r *maintenanceResource) read(ctx context.Context, s *maintenanceModel, diags *diag.Diagnostics) bool {
	m, monitorIDs, pageIDs, err := r.client.GetMaintenance(ctx, s.ID.ValueInt64())
	if errors.Is(err, kuma.ErrNotFound) {
		return false
	}

	if err != nil {
		errorDiag(diags, "Read maintenance", err)

		return true
	}

	// Maintenance from before time zones has no option: it runs in the
	// server's zone.
	tz := cmp.Or(m.TimezoneOption, kuma.SameAsServer)
	loc := kuma.LocationOrUTC(m.Timezone)

	s.Title = types.StringValue(m.Title)
	s.Description = nullIfEmpty(m.Description)
	s.Strategy = types.StringValue(m.Strategy)
	s.Active = types.BoolValue(bool(m.Active))
	s.Timezone = types.StringValue(tz)
	s.Status = types.StringValue(m.Status)
	s.MonitorIDs = int64Set(sorted(monitorIDs))
	s.StatusPageIDs = int64Set(sorted(pageIDs))

	used := maintenanceAttrs[m.Strategy]
	uses := func(name string) bool { return slices.Contains(used, name) }

	s.StartDate = readDate(m.DateRange, 0, uses("start_date"), loc, s.StartDate)
	s.EndDate = readDate(m.DateRange, 1, uses("end_date"), loc, s.EndDate)

	s.StartTime, s.EndTime = types.StringNull(), types.StringNull()
	if uses("start_time") && len(m.TimeRange) == 2 {
		s.StartTime = types.StringValue(fmt.Sprintf("%02d:%02d", m.TimeRange[0].Hours, m.TimeRange[0].Minutes))
		s.EndTime = types.StringValue(fmt.Sprintf("%02d:%02d", m.TimeRange[1].Hours, m.TimeRange[1].Minutes))
	}

	s.IntervalDay = types.Int64Null()
	if uses("interval_day") {
		s.IntervalDay = types.Int64Value(int64(m.IntervalDay))
	}

	s.Weekdays = types.SetNull(types.Int64Type)
	if uses("weekdays") {
		days := make([]int64, 0, len(m.Weekdays))
		for _, d := range m.Weekdays {
			days = append(days, int64(d))
		}

		s.Weekdays = int64Set(sorted(days))
	}

	s.DaysOfMonth = types.SetNull(types.StringType)
	if uses("days_of_month") {
		days := make([]string, 0, len(m.DaysOfMonth))
		for _, d := range m.DaysOfMonth {
			days = append(days, string(d))
		}

		s.DaysOfMonth = stringSet(days)
	}

	s.Cron, s.DurationMinutes = types.StringNull(), types.Int64Null()
	if uses("cron") {
		s.Cron = types.StringValue(m.Cron)
		s.DurationMinutes = types.Int64Value(int64(m.DurationMinutes))
	}

	return true
}

// readDate reads the i-th date of a maintenance's range: null when its
// strategy does not use it or it is not set.
func readDate(dates []*string, i int, used bool, loc *time.Location, prior timetypes.RFC3339) timetypes.RFC3339 {
	if !used || i >= len(dates) || dates[i] == nil {
		return timetypes.NewRFC3339Null()
	}

	return timestamp(*dates[i], loc, prior)
}

func sorted(ids []int64) []int64 {
	slices.Sort(ids)

	return ids
}

func (r *maintenanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state maintenanceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	plan, m, ok := r.planned(ctx, req.Plan, &resp.Diagnostics)
	if !ok || resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	m.ID = kuma.Int(id)

	if err := r.client.EditMaintenance(ctx, m); err != nil {
		errorDiag(&resp.Diagnostics, "Update maintenance", err)

		return
	}

	if !plan.Active.ValueBool() {
		if err := r.client.PauseMaintenance(ctx, id); err != nil {
			errorDiag(&resp.Diagnostics, "Pause maintenance", err)

			return
		}
	}

	r.setLinks(ctx, id, plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	mustExist(r.read(ctx, &plan, &resp.Diagnostics), "maintenance", &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *maintenanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteMaintenance(ctx, id.ValueInt64()); err != nil {
		errorDiag(&resp.Diagnostics, "Delete maintenance", err)
	}
}

func (r *maintenanceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}

// timezoneValidator accepts IANA zone names and SAME_AS_SERVER.
type timezoneValidator struct{}

func (timezoneValidator) Description(_ context.Context) string {
	return "must be an IANA time zone name or SAME_AS_SERVER"
}

func (v timezoneValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (timezoneValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	tz := req.ConfigValue.ValueString()
	if tz == kuma.SameAsServer {
		return
	}

	if _, err := time.LoadLocation(tz); err != nil || tz == "" || tz == "Local" {
		resp.Diagnostics.AddAttributeError(req.Path, "Unknown time zone",
			fmt.Sprintf("%q is not an IANA time zone name or SAME_AS_SERVER.", tz))
	}
}
