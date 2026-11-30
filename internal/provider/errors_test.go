package provider

import (
	"context"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// What the server refuses reaches the user as an error on the resource.
func TestAccServerRefusals(t *testing.T) {
	n := name("refused")

	monitor := func(extra string) string {
		return hcl(`
resource "uptimekuma_monitor" "m" {
  name = %q
  %s
}
`, n, extra)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      monitor(`type = "system-service"`),
				ExpectError: regexp.MustCompile(`Service Name is required`),
			},
			{
				Config: monitor(`type = "push"`),
			},
			{
				Config:      monitor(`type = "pm2"`),
				ExpectError: regexp.MustCompile(`PM2 process name is required`),
			},
			{
				Config: hcl(`
resource "uptimekuma_maintenance" "m" {
  title            = %q
  strategy         = "cron"
  cron             = "not a cron"
  duration_minutes = 10
}
`, n),
				ExpectError: regexp.MustCompile(`Create maintenance`),
			},
			{
				Config: hcl(`
resource "uptimekuma_status_page" "a" {
  slug  = %[1]q
  title = "a"
}

resource "uptimekuma_status_page" "b" {
  slug       = %[1]q
  title      = "b"
  depends_on = [uptimekuma_status_page.a]
}
`, n),
				ExpectError: regexp.MustCompile(`Create status page`),
			},
			{
				Config: hcl(`
resource "uptimekuma_status_page" "a" {
  slug  = %[1]q
  title = "a"
}
`, n),
			},
		},
	})
}

func TestMonitor_pingTimeout(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "uptimekuma_monitor" "m" {
  name     = "x"
  type     = "ping"
  hostname = "192.0.2.1"
  timeout  = 10.5
}
`,
				ExpectError: regexp.MustCompile(`A ping monitor's timeout is whole seconds`),
				PlanOnly:    true,
			},
		},
	})
}

func TestValidators(t *testing.T) {
	ctx := context.Background()

	for _, v := range []validator.String{jsonValidator{}, jsonObjectValidator{}, timezoneValidator{}} {
		if v.Description(ctx) == "" || v.MarkdownDescription(ctx) != v.Description(ctx) {
			t.Errorf("%T has no description", v)
		}
	}

	for _, m := range []planmodifier.String{pushTokenPlan{}} {
		if m.MarkdownDescription(ctx) != m.Description(ctx) {
			t.Errorf("%T descriptions differ", m)
		}
	}

	check := func(v validator.String, value string) bool {
		var resp validator.StringResponse
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, &resp)

		return !resp.Diagnostics.HasError()
	}

	for value, want := range map[string]bool{`{"a":1}`: true, `[1]`: true, `{`: false} {
		if got := check(jsonValidator{}, value); got != want {
			t.Errorf("jsonValidator(%s) = %v", value, got)
		}
	}

	for value, want := range map[string]bool{`{"a":1}`: true, `[1]`: false, `null`: false} {
		if got := check(jsonObjectValidator{}, value); got != want {
			t.Errorf("jsonObjectValidator(%s) = %v", value, got)
		}
	}

	for value, want := range map[string]bool{"UTC": true, "SAME_AS_SERVER": true, "Europe/Berlin": true, "Local": false, "Mars/Base": false} {
		if got := check(timezoneValidator{}, value); got != want {
			t.Errorf("timezoneValidator(%s) = %v", value, got)
		}
	}
}
