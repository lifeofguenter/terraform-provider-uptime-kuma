package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccMaintenance(t *testing.T) {
	n := name("maintenance")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_monitor" "m" {
  name = %q
  type = "push"
}

resource "uptimekuma_status_page" "p" {
  slug  = %[1]q
  title = "Maintenance test"
}

resource "uptimekuma_maintenance" "single" {
  title           = %[1]q
  description     = "Database upgrade"
  strategy        = "single"
  start_date      = "2099-03-01T22:00:00Z"
  end_date        = "2099-03-02T01:30:00+01:00"
  timezone        = "Europe/Berlin"
  monitor_ids     = [uptimekuma_monitor.m.id]
  status_page_ids = [uptimekuma_status_page.p.id]
}

resource "uptimekuma_maintenance" "weekly" {
  title      = "%[1]s-weekly"
  strategy   = "recurring-weekday"
  weekdays   = [0, 6]
  start_time = "02:00"
  end_time   = "03:30"
}

resource "uptimekuma_maintenance" "cron" {
  title            = "%[1]s-cron"
  strategy         = "cron"
  cron             = "30 3 * * 1"
  duration_minutes = 45
  active           = false
}

resource "uptimekuma_maintenance" "every3days" {
  title        = "%[1]s-every3days"
  strategy     = "recurring-interval"
  interval_day = 3
  start_time   = "04:00"
  end_time     = "04:30"
}

resource "uptimekuma_maintenance" "monthly" {
  title         = "%[1]s-monthly"
  strategy      = "recurring-day-of-month"
  days_of_month = ["1", "15", "lastDay1"]
  start_time    = "23:00"
  end_time      = "01:00"
  timezone      = "SAME_AS_SERVER"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "start_date", "2099-03-01T22:00:00Z"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "end_date", "2099-03-02T01:30:00+01:00"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "monitor_ids.#", "1"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "status_page_ids.#", "1"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "status", "scheduled"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.weekly", "weekdays.#", "2"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.weekly", "start_time", "02:00"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.cron", "duration_minutes", "45"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.cron", "status", "inactive"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.monthly", "days_of_month.#", "3"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.every3days", "interval_day", "3"),
				),
			},
			{
				ResourceName:      "uptimekuma_maintenance.weekly",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hcl(`
resource "uptimekuma_maintenance" "single" {
  title    = %q
  strategy = "manual"
  active   = false
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "strategy", "manual"),
					resource.TestCheckResourceAttr("uptimekuma_maintenance.single", "monitor_ids.#", "0"),
					resource.TestCheckNoResourceAttr("uptimekuma_maintenance.single", "start_date"),
					resource.TestCheckNoResourceAttr("uptimekuma_maintenance.single", "description"),
				),
			},
		},
	})
}

func TestAccMaintenance_invalid(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "uptimekuma_maintenance" "m" {
  title      = "bad"
  strategy   = "single"
  start_time = "02:00"
}
`,
				ExpectError: regexp.MustCompile(`(?s)(needs start_date.*start_time is not used|start_time is not used.*needs start_date)`),
				PlanOnly:    true,
			},
			{
				Config: `
resource "uptimekuma_maintenance" "m" {
  title    = "bad"
  strategy = "manual"
  timezone = "Mars/Olympus"
}
`,
				ExpectError: regexp.MustCompile(`Unknown time zone`),
				PlanOnly:    true,
			},
			{
				Config: `
resource "uptimekuma_maintenance" "m" {
  title         = "bad"
  strategy      = "recurring-day-of-month"
  days_of_month = ["lastDay2"]
  start_time    = "01:00"
  end_time      = "02:00"
}
`,
				ExpectError: regexp.MustCompile(`must be 1 to 31 or lastDay1`),
				PlanOnly:    true,
			},
		},
	})
}
