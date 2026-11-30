package provider

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kumatest"
)

// Objects deleted outside Terraform leave the state on the next refresh,
// and destroying them afterwards is not an error.
func TestAccDeletedOutsideTerraform(t *testing.T) {
	n := name("gone")
	ids := map[string]int64{}

	config := hcl(`
resource "uptimekuma_monitor" "m" {
  name = %[1]q
  type = "push"
}

resource "uptimekuma_tag" "t" {
  name  = %[1]q
  color = "#000000"
}

resource "uptimekuma_notification" "n" {
  name = %[1]q
  type = "webhook"
}

resource "uptimekuma_proxy" "p" {
  protocol = "http"
  host     = "%[1]s.example.com"
  port     = 8080
}

resource "uptimekuma_docker_host" "d" {
  name          = %[1]q
  docker_type   = "socket"
  docker_daemon = "/var/run/docker.sock"
}

resource "uptimekuma_remote_browser" "b" {
  name = %[1]q
  url  = "ws://%[1]s.example.com"
}

resource "uptimekuma_api_key" "k" {
  name = %[1]q
}

resource "uptimekuma_maintenance" "w" {
  title    = %[1]q
  strategy = "manual"
}

resource "uptimekuma_status_page" "s" {
  slug  = %[1]q
  title = %[1]q
}
`, n)

	remember := func(s *terraform.State) error {
		for _, r := range []string{"m", "t", "n", "p", "d", "b", "k", "w", "s"} {
			for addr, rs := range s.RootModule().Resources {
				if len(addr) > 2 && addr[len(addr)-2:] == "."+r {
					id, err := strconv.ParseInt(rs.Primary.Attributes["id"], 10, 64)
					if err != nil {
						return fmt.Errorf("%s: %w", addr, err)
					}

					ids[r] = id
				}
			}
		}

		return nil
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  remember,
			},
			{
				PreConfig: func() {
					c := kumatest.Client(t)
					ctx := context.Background()

					for _, err := range []error{
						c.DeleteMonitor(ctx, ids["m"]),
						c.DeleteTag(ctx, ids["t"]),
						c.DeleteNotification(ctx, ids["n"]),
						c.DeleteProxy(ctx, ids["p"]),
						c.DeleteDockerHost(ctx, ids["d"]),
						c.DeleteRemoteBrowser(ctx, ids["b"]),
						c.DeleteAPIKey(ctx, ids["k"]),
						c.DeleteMaintenance(ctx, ids["w"]),
						c.DeleteStatusPage(ctx, n),
					} {
						if err != nil {
							t.Fatal(err)
						}
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
