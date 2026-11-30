package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccMonitor_http(t *testing.T) {
	n := name("http")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_tag" "env" {
  name  = "%[1]s-env"
  color = "#16a34a"
}

resource "uptimekuma_notification" "hook" {
  name = "%[1]s-hook"
  type = "webhook"
  config = jsonencode({
    webhookURL         = "https://hooks.example.com/kuma"
    webhookContentType = "json"
  })
}

resource "uptimekuma_monitor" "m" {
  name     = %[1]q
  type     = "http"
  url      = "https://example.com"
  interval = 120
  headers  = jsonencode({ "X-Probe" = "terraform" })

  notification_ids = [uptimekuma_notification.hook.id]

  tags = [
    { tag_id = uptimekuma_tag.env.id, value = "prod" },
    { tag_id = uptimekuma_tag.env.id },
  ]
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "name", n),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "type", "http"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "url", "https://example.com"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "interval", "120"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "method", "GET"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "active", "true"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "accepted_status_codes.#", "1"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "accepted_status_codes.0", "200-299"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "notification_ids.#", "1"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "tags.#", "2"),
					resource.TestCheckNoResourceAttr("uptimekuma_monitor.m", "push_token"),
				),
			},
			{
				ResourceName:      "uptimekuma_monitor.m",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hcl(`
resource "uptimekuma_tag" "env" {
  name  = "%[1]s-env"
  color = "#16a34a"
}

resource "uptimekuma_monitor" "m" {
  name                  = "%[1]s-keyword"
  type                  = "keyword"
  url                   = "https://example.com/health"
  keyword               = "ok"
  method                = "POST"
  body                  = "{}"
  accepted_status_codes = ["200", "300-399"]
  max_retries           = 3
  timeout               = 12.5
  active                = false

  tags = [
    { tag_id = uptimekuma_tag.env.id, value = "staging" },
  ]
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "name", n+"-keyword"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "type", "keyword"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "keyword", "ok"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "method", "POST"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "accepted_status_codes.#", "2"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "timeout", "12.5"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "active", "false"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "notification_ids.#", "0"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "tags.#", "1"),
					resource.TestCheckNoResourceAttr("uptimekuma_monitor.m", "headers"),
				),
			},
		},
	})
}

func TestAccMonitor_pushAndGroup(t *testing.T) {
	n := name("push")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_monitor" "group" {
  name   = "%[1]s-group"
  type   = "group"
  active = false
}

resource "uptimekuma_monitor" "push" {
  name      = %[1]q
  type      = "push"
  parent_id = uptimekuma_monitor.group.id
}

data "uptimekuma_monitor" "push" {
  name = uptimekuma_monitor.push.name
}

resource "uptimekuma_monitor" "late" {
  name = "%[1]s-late"
  type = "http"
  url  = "https://example.com"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("uptimekuma_monitor.push", "parent_id", "uptimekuma_monitor.group", "id"),
					resource.TestMatchResourceAttr("uptimekuma_monitor.push", "push_token", regexpPushToken),
					resource.TestCheckResourceAttrPair("data.uptimekuma_monitor.push", "push_token", "uptimekuma_monitor.push", "push_token"),
					resource.TestCheckResourceAttrPair("data.uptimekuma_monitor.push", "parent_id", "uptimekuma_monitor.group", "id"),
					resource.TestCheckResourceAttr("data.uptimekuma_monitor.push", "type", "push"),
					// Its own setting, though the paused group stops it.
					resource.TestCheckResourceAttr("uptimekuma_monitor.push", "active", "true"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.group", "active", "false"),
				),
			},
			{
				Config: hcl(`
resource "uptimekuma_monitor" "group" {
  name = "%[1]s-group"
  type = "group"
}

resource "uptimekuma_monitor" "push" {
  name       = %[1]q
  type       = "push"
  push_token = "fixed-token-%[1]s"
}

# Becomes a push monitor: it gets a token.
resource "uptimekuma_monitor" "late" {
  name = "%[1]s-late"
  type = "push"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("uptimekuma_monitor.late", "push_token", regexpPushToken),
					resource.TestCheckResourceAttr("uptimekuma_monitor.push", "push_token", "fixed-token-"+n),
					resource.TestCheckNoResourceAttr("uptimekuma_monitor.push", "parent_id"),
				),
			},
		},
	})
}

var regexpPushToken = regexp.MustCompile(`^[A-Za-z0-9]{32}$`)
