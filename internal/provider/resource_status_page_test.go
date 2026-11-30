package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccStatusPage(t *testing.T) {
	n := name("page")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_monitor" "a" {
  name = "%[1]s-a"
  type = "push"
}

resource "uptimekuma_monitor" "b" {
  name = "%[1]s-b"
  type = "http"
  url  = "https://example.com"
}

resource "uptimekuma_monitor" "c" {
  name = "%[1]s-c"
  type = "http"
  url  = "https://example.org"
}

resource "uptimekuma_status_page" "p" {
  slug            = %[1]q
  title           = "Service status"
  description     = "Everything we run"
  footer_text     = "Questions? Mail ops."
  show_tags       = true
  domain_names    = ["%[1]s.status.example.com"]
  analytics_type  = "plausible"
  analytics_id    = "status.example.com"

  groups = [
    {
      name     = "Web"
      monitors = [{ id = uptimekuma_monitor.b.id, send_url = true }, { id = uptimekuma_monitor.a.id, send_url = true, url = "https://docs.example.com/a" }]
    },
    {
      name     = "Other"
      monitors = [{ id = uptimekuma_monitor.c.id, send_url = true, url = "https://example.org" }]
    },
  ]
}

data "uptimekuma_status_page" "p" {
  slug = uptimekuma_status_page.p.slug
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "title", "Service status"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "theme", "auto"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "icon", "/icon.svg"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "domain_names.#", "1"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.#", "2"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.0.monitors.#", "2"),
					resource.TestCheckResourceAttrPair("uptimekuma_status_page.p", "groups.0.monitors.0.id", "uptimekuma_monitor.b", "id"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.0.monitors.0.send_url", "true"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.0.monitors.1.send_url", "true"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.0.monitors.1.url", "https://docs.example.com/a"),
					resource.TestCheckNoResourceAttr("uptimekuma_status_page.p", "groups.0.monitors.0.url"),
					// The monitor's own address, written out: kept as configured.
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.1.monitors.0.url", "https://example.org"),
					resource.TestCheckResourceAttrPair("data.uptimekuma_status_page.p", "id", "uptimekuma_status_page.p", "id"),
					resource.TestCheckResourceAttr("data.uptimekuma_status_page.p", "description", "Everything we run"),
				),
			},
			{
				ResourceName:                         "uptimekuma_status_page.p",
				ImportState:                          true,
				ImportStateId:                        n,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "slug",
				// A link to the monitor's own address reads as no link.
				ImportStateVerifyIgnore: []string{"groups.1.monitors.0.url"},
			},
			{
				Config: hcl(`
resource "uptimekuma_status_page" "p" {
  slug  = "%s-moved"
  title = "Status"
  theme = "dark"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "slug", n+"-moved"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "theme", "dark"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "groups.#", "0"),
					resource.TestCheckResourceAttr("uptimekuma_status_page.p", "domain_names.#", "0"),
					resource.TestCheckNoResourceAttr("uptimekuma_status_page.p", "description"),
				),
			},
		},
	})
}

func TestStatusPage_invalid(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "uptimekuma_status_page" "p" {
  slug   = "x"
  title  = "x"
  groups = [{ name = "g", monitors = [{ id = 1, url = "https://example.com" }] }]
}
`,
				ExpectError: regexp.MustCompile(`url needs send_url`),
				PlanOnly:    true,
			},
			{
				Config: `
resource "uptimekuma_status_page" "p" {
  slug         = "x"
  title        = "x"
  icon         = "data:image/png;base64,AAAA"
  domain_names = ["status example.com"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)must be a path starting with / or an http\(s\) URL.*must be a host name|must be a host name.*must be a path starting`),
				PlanOnly:    true,
			},
		},
	})
}
