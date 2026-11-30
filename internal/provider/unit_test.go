package provider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

// A request whose values do not fit the resource's schema is refused before
// anything reaches the server: the resources here have no client, so a call
// that got that far would panic.
func TestMalformedRequestsStopEarly(t *testing.T) {
	ctx := context.Background()

	bogus := rschema.Schema{Attributes: map[string]rschema.Attribute{"bogus": rschema.StringAttribute{Optional: true}}}
	raw := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{"bogus": tftypes.String}},
		map[string]tftypes.Value{"bogus": tftypes.NewValue(tftypes.String, "x")})

	plan := tfsdk.Plan{Schema: bogus, Raw: raw}
	state := tfsdk.State{Schema: bogus, Raw: raw}
	config := tfsdk.Config{Schema: bogus, Raw: raw}

	p := New("test")()

	for _, newResource := range p.Resources(ctx) {
		r := newResource()

		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: TypeName}, &meta)

		check := func(op string, d diag.Diagnostics) {
			if !d.HasError() {
				t.Errorf("%s %s: no error for a malformed request", meta.TypeName, op)
			}
		}

		var create resource.CreateResponse
		create.State = state
		r.Create(ctx, resource.CreateRequest{Plan: plan, Config: config}, &create)
		check("Create", create.Diagnostics)

		var read resource.ReadResponse
		read.State = state
		r.Read(ctx, resource.ReadRequest{State: state}, &read)
		check("Read", read.Diagnostics)

		var update resource.UpdateResponse
		update.State = state
		r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state, Config: config}, &update)
		check("Update", update.Diagnostics)

		var del resource.DeleteResponse
		del.State = state
		r.Delete(ctx, resource.DeleteRequest{State: state}, &del)
		check("Delete", del.Diagnostics)

		if v, ok := r.(resource.ResourceWithValidateConfig); ok {
			var resp resource.ValidateConfigResponse
			v.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config}, &resp)
			check("ValidateConfig", resp.Diagnostics)
		}
	}

	for _, newDataSource := range p.DataSources(ctx) {
		d := newDataSource()

		var resp datasource.ReadResponse
		resp.State = state
		d.Read(ctx, datasource.ReadRequest{Config: config}, &resp)

		if !resp.Diagnostics.HasError() {
			t.Errorf("%T Read: no error for a malformed request", d)
		}
	}

	var resp provider.ConfigureResponse
	p.Configure(ctx, provider.ConfigureRequest{Config: config}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Error("provider Configure: no error for a malformed configuration")
	}
}

func TestConfigureRejectsForeignProviderData(t *testing.T) {
	var b base

	var diags diag.Diagnostics
	b.configure("not a client", &diags)

	if !diags.HasError() || b.client != nil {
		t.Fatal("foreign provider data accepted")
	}
}

func TestImportNeedsANumericID(t *testing.T) {
	ctx := context.Background()
	r := newTagResource()

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}

	r.(resource.ResourceWithImportState).ImportState(ctx, resource.ImportStateRequest{ID: "abc"}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("import of a non-numeric id accepted")
	}
}

func TestFieldValuesFromTheServer(t *testing.T) {
	ctx := context.Background()
	field := func(kind fieldKind, def any) monitorField {
		return monitorField{attr: "x", key: "x", kind: kind, def: def}
	}

	for name, tt := range map[string]struct {
		f    monitorField
		raw  string
		want attr.Value
		err  bool
	}{
		"text from an object":     {f: field(kindString, nil), raw: `{}`, err: true},
		"text from a boolean":     {f: field(kindString, nil), raw: `true`, want: types.StringValue("true")},
		"number from null":        {f: field(kindInt, 1), raw: `null`, want: types.Int64Value(0)},
		"number from text":        {f: field(kindInt, 1), raw: `"x"`, err: true},
		"float from null":         {f: field(kindFloat, 1.0), raw: `null`, want: types.Float64Value(0)},
		"float from an object":    {f: field(kindFloat, 1.0), raw: `{}`, err: true},
		"float from text":         {f: field(kindFloat, 1.0), raw: `"abc"`, err: true},
		"boolean from a number":   {f: field(kindBool, false), raw: `2`, err: true},
		"list from an object":     {f: field(kindStringList, []string{}), raw: `{}`, err: true},
		"JSON text from an array": {f: field(kindJSONText, nil), raw: `[]`, err: true},
		"JSON value from null":    {f: field(kindJSONValue, "[]"), raw: `null`, want: types.StringValue("[]")},
	} {
		got, err := tt.f.value(ctx, json.RawMessage(tt.raw), nil)
		if (err != nil) != tt.err {
			t.Errorf("%s: err = %v", name, err)

			continue
		}

		if !tt.err && !got.Equal(tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}

func TestWriteFieldsReportsUnexpectedValues(t *testing.T) {
	ctx := context.Background()

	var schemaResp resource.SchemaResponse
	newMonitorResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}

	var diags diag.Diagnostics
	writeFields(ctx, kuma.Monitor{"interval": json.RawMessage(`"soon"`)}, nil, &state, &diags)

	if !diags.HasError() {
		t.Fatal("an interval of \"soon\" went into the state")
	}
}

func TestJSONHelpers(t *testing.T) {
	if !jsonEqual("{", "{") || jsonEqual("{", "}") {
		t.Error("jsonEqual of invalid JSON is not a text comparison")
	}

	if compactJSON("{ ") != "{ " {
		t.Error("compactJSON changed invalid JSON")
	}

	if !nullableInt([]byte(`"x"`)).IsNull() {
		t.Error("nullableInt of text is not null")
	}
}

func TestTimestamp(t *testing.T) {
	berlin := kuma.LocationOrUTC("Europe/Berlin")
	prior := timetypes.NewRFC3339ValueMust("2099-03-01T23:00:00+01:00")

	if got := timestamp("2099-03-01 23:00:00", berlin, prior); got != prior {
		t.Errorf("same instant: %v, want the prior text", got)
	}

	if got := timestamp("2099-03-02 23:00:00", berlin, prior); got.ValueString() != "2099-03-02T23:00:00+01:00" {
		t.Errorf("other instant: %v", got)
	}

	if !timestamp("", berlin, prior).IsNull() || !timestamp("soon", berlin, prior).IsNull() {
		t.Error("an empty or unreadable date is not null")
	}

	start := "2099-03-01 23:00:00"
	if !readDate([]*string{&start}, 0, false, berlin, prior).IsNull() || !readDate([]*string{&start}, 1, true, berlin, prior).IsNull() {
		t.Error("an unused or missing date is not null")
	}
}

func TestNotificationConfigMustBeJSON(t *testing.T) {
	r := &notificationResource{}

	if _, err := r.save(context.Background(), 0, &notificationModel{Config: types.StringValue("[")}); err == nil {
		t.Fatal("invalid config saved")
	}
}

func TestStatusPageValidateConfigWithUnknowns(t *testing.T) {
	ctx := context.Background()
	r := newStatusPageResource().(*statusPageResource)

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	typ := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	groupsType := typ.AttributeTypes["groups"].(tftypes.List)
	groupType := groupsType.ElementType.(tftypes.Object)

	config := func(groups tftypes.Value) tfsdk.Config {
		attrs := map[string]tftypes.Value{}
		for name, at := range typ.AttributeTypes {
			attrs[name] = tftypes.NewValue(at, nil)
		}

		attrs["groups"] = groups

		return tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, attrs)}
	}

	for name, groups := range map[string]tftypes.Value{
		"unknown group": tftypes.NewValue(groupsType, []tftypes.Value{tftypes.NewValue(groupType, tftypes.UnknownValue)}),
		"unknown monitors": tftypes.NewValue(groupsType, []tftypes.Value{tftypes.NewValue(groupType, map[string]tftypes.Value{
			"name":     tftypes.NewValue(tftypes.String, "g"),
			"monitors": tftypes.NewValue(groupType.AttributeTypes["monitors"], tftypes.UnknownValue),
		})}),
	} {
		var resp resource.ValidateConfigResponse
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config(groups)}, &resp)

		if resp.Diagnostics.HasError() {
			t.Errorf("%s: %v", name, resp.Diagnostics)
		}
	}
}
