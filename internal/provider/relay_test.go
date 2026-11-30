package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kumatest"
)

// What the provider does when the server refuses a call, loses a list or
// goes away: each resource reports it on the operation that failed. The
// failures come from a relay in front of the test instance; these tests
// share it, so none runs in parallel.

type failure struct {
	// fail sets up the relay for the step; nil passes everything on.
	fail    func(r *kumatest.Relay)
	config  string
	destroy bool
	// expect matches the error; empty means the step must succeed.
	expect string
}

func refuse(events ...string) func(r *kumatest.Relay) {
	return func(r *kumatest.Relay) {
		for _, e := range events {
			r.Refuse(e, "refused by the test")
		}
	}
}

func drop(event string) func(r *kumatest.Relay) {
	return func(r *kumatest.Relay) { r.Drop(event) }
}

func lockOut(r *kumatest.Relay) { r.CutAndLockOut() }

func relayTest(t *testing.T, failures []failure) {
	t.Helper()

	r := kumatest.SharedRelay(t)
	provider := fmt.Sprintf("provider \"uptimekuma\" {\n  url = %q\n}\n\n", r.URL)

	steps := make([]resource.TestStep, 0, len(failures))

	for _, f := range failures {
		step := resource.TestStep{
			PreConfig: func() {
				r.Reset()

				if f.fail != nil {
					f.fail(r)
				}
			},
			Config:  provider + f.config,
			Destroy: f.destroy,
		}

		if f.expect != "" {
			step.ExpectError = regexp.MustCompile(f.expect)
		}

		steps = append(steps, step)
	}

	t.Cleanup(r.Reset)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestRelayMonitor(t *testing.T) {
	n := name("relay-monitor")

	tagged := hcl(`
resource "uptimekuma_tag" "t" {
  name  = %[1]q
  color = "#000000"
}

resource "uptimekuma_monitor" "m" {
  name = %[1]q
  type = "push"
  tags = [{ tag_id = uptimekuma_tag.t.id, value = "a" }]
}
`, n)

	renamed := hcl(`
resource "uptimekuma_tag" "t" {
  name  = %[1]q
  color = "#000000"
}

resource "uptimekuma_monitor" "m" {
  name = "%[1]s-2"
  type = "push"
  tags = [{ tag_id = uptimekuma_tag.t.id, value = "a" }]
}
`, n)

	untagged := hcl(`
resource "uptimekuma_tag" "t" {
  name  = %[1]q
  color = "#000000"
}

resource "uptimekuma_monitor" "m" {
  name = "%[1]s-2"
  type = "push"
}
`, n)

	paused := hcl(`
resource "uptimekuma_tag" "t" {
  name  = %[1]q
  color = "#000000"
}

resource "uptimekuma_monitor" "m" {
  name   = "%[1]s-2"
  type   = "push"
  active = false
}
`, n)

	relayTest(t, []failure{
		{fail: refuse("add"), config: tagged, expect: "Create monitor"},
		{fail: refuse("getMonitor"), config: tagged, expect: "Read monitor"},
		{fail: refuse("addMonitorTag"), config: tagged, expect: "Tag monitor"},
		{config: tagged},
		{fail: refuse("getMonitor"), config: tagged, expect: "Read monitor"},
		{fail: refuse("editMonitor"), config: renamed, expect: "Update monitor"},
		{fail: refuse("deleteMonitorTag"), config: untagged, expect: "Tag monitor"},
		{fail: refuse("pauseMonitor"), config: paused, expect: "Update monitor"},
		{fail: refuse("deleteMonitor"), config: paused, destroy: true, expect: "Delete monitor"},
		{config: paused},
	})
}

func TestRelayTag(t *testing.T) {
	n := name("relay-tag")
	config := func(color string) string {
		return hcl(`
resource "uptimekuma_tag" "t" {
  name  = %q
  color = %q
}
`, n, color)
	}

	relayTest(t, []failure{
		{fail: refuse("addTag"), config: config("#111111"), expect: "Create tag"},
		{config: config("#111111")},
		{fail: refuse("getTags"), config: config("#111111"), expect: "Read tag"},
		{fail: refuse("editTag"), config: config("#222222"), expect: "Update tag"},
		{fail: refuse("deleteTag"), config: config("#111111"), destroy: true, expect: "Delete tag"},
		{config: config("#111111")},
	})
}

func TestRelayNotification(t *testing.T) {
	n := name("relay-notification")
	config := func(suffix string) string {
		return hcl(`
resource "uptimekuma_notification" "n" {
  name = "%s%s"
  type = "webhook"
}
`, n, suffix)
	}

	relayTest(t, []failure{
		{fail: refuse("addNotification"), config: config(""), expect: "Create notification"},
		{fail: drop("notificationList"), config: config(""), expect: "not on the server after saving"},
		{config: config("")},
		{fail: lockOut, config: config(""), expect: "Read notification"},
		{fail: refuse("addNotification"), config: config("-2"), expect: "Update notification"},
		{fail: refuse("deleteNotification"), config: config(""), destroy: true, expect: "Delete notification"},
		{config: config("")},
	})
}

func TestRelayProxy(t *testing.T) {
	n := name("relay-proxy")
	config := func(port int) string {
		return hcl(`
resource "uptimekuma_proxy" "p" {
  protocol = "http"
  host     = "%s.example.com"
  port     = %d
}
`, n, port)
	}

	relayTest(t, []failure{
		{fail: refuse("addProxy"), config: config(3128), expect: "Create proxy"},
		{fail: drop("proxyList"), config: config(3128), expect: "Read proxy"},
		{config: config(3128)},
		{fail: lockOut, config: config(3128), expect: "Read proxy"},
		{fail: refuse("addProxy"), config: config(3129), expect: "Update proxy"},
		{fail: refuse("deleteProxy"), config: config(3128), destroy: true, expect: "Delete proxy"},
		{config: config(3128)},
	})
}

func TestRelayDockerHost(t *testing.T) {
	n := name("relay-docker")
	config := func(daemon string) string {
		return hcl(`
resource "uptimekuma_docker_host" "d" {
  name          = %q
  docker_type   = "socket"
  docker_daemon = %q
}
`, n, daemon)
	}

	relayTest(t, []failure{
		{fail: refuse("addDockerHost"), config: config("/a.sock"), expect: "Create Docker host"},
		{config: config("/a.sock")},
		{fail: lockOut, config: config("/a.sock"), expect: "Read Docker host"},
		{fail: refuse("addDockerHost"), config: config("/b.sock"), expect: "Update Docker host"},
		{fail: refuse("deleteDockerHost"), config: config("/a.sock"), destroy: true, expect: "Delete Docker host"},
		{config: config("/a.sock")},
	})
}

func TestRelayRemoteBrowser(t *testing.T) {
	n := name("relay-browser")
	config := func(host string) string {
		return hcl(`
resource "uptimekuma_remote_browser" "b" {
  name = %q
  url  = "ws://%s.example.com"
}
`, n, host)
	}

	relayTest(t, []failure{
		{fail: refuse("addRemoteBrowser"), config: config("a"), expect: "Create remote browser"},
		{config: config("a")},
		{fail: lockOut, config: config("a"), expect: "Read remote browser"},
		{fail: refuse("addRemoteBrowser"), config: config("b"), expect: "Update remote browser"},
		{fail: refuse("deleteRemoteBrowser"), config: config("a"), destroy: true, expect: "Delete remote browser"},
		{config: config("a")},
	})
}

func TestRelayAPIKey(t *testing.T) {
	n := name("relay-key")
	config := func(active bool) string {
		return hcl(`
resource "uptimekuma_api_key" "k" {
  name   = %q
  active = %t
}
`, n, active)
	}

	relayTest(t, []failure{
		{fail: refuse("addAPIKey"), config: config(true), expect: "Create API key"},
		{fail: drop("apiKeyList"), config: config(true), expect: "not on the server after saving"},
		{config: config(true)},
		{fail: refuse("getAPIKeyList"), config: config(true), expect: "Read API key"},
		{fail: refuse("disableAPIKey"), config: config(false), expect: "Update API key"},
		{fail: refuse("deleteAPIKey"), config: config(true), destroy: true, expect: "Delete API key"},
		{config: config(true)},
	})
}

func TestRelayMaintenance(t *testing.T) {
	n := name("relay-maintenance")
	config := func(title string, active bool, tz string) string {
		return hcl(`
resource "uptimekuma_monitor" "m" {
  name = %[1]q
  type = "push"
}

resource "uptimekuma_status_page" "p" {
  slug  = %[1]q
  title = %[1]q
}

resource "uptimekuma_maintenance" "w" {
  title           = %[2]q
  strategy        = "manual"
  active          = %[3]t
  timezone        = %[4]q
  monitor_ids     = [uptimekuma_monitor.m.id]
  status_page_ids = [uptimekuma_status_page.p.id]
}
`, n, title, active, tz)
	}

	alone := hcl(`
resource "uptimekuma_maintenance" "alone" {
  title    = "%s-alone"
  strategy = "manual"
  timezone = "SAME_AS_SERVER"
}
`, n)

	relayTest(t, []failure{
		{fail: lockOut, config: alone, expect: "Time zone"},
		{fail: refuse("addMaintenance"), config: config(n, true, "UTC"), expect: "Create maintenance"},
		{fail: refuse("pauseMaintenance"), config: config(n, false, "UTC"), expect: "Pause maintenance"},
		{fail: refuse("addMonitorMaintenance"), config: config(n, true, "UTC"), expect: "Set maintenance monitors"},
		{fail: refuse("addMaintenanceStatusPage"), config: config(n, true, "UTC"), expect: "Set maintenance status pages"},
		{fail: refuse("getMonitorMaintenance"), config: config(n, true, "UTC"), expect: "Read maintenance"},
		{config: config(n, true, "UTC")},
		{fail: refuse("getMaintenance"), config: config(n, true, "UTC"), expect: "Read maintenance"},
		{fail: refuse("editMaintenance"), config: config(n+"-2", true, "UTC"), expect: "Update maintenance"},
		{fail: refuse("pauseMaintenance"), config: config(n, false, "UTC"), expect: "Pause maintenance"},
		{fail: refuse("addMonitorMaintenance"), config: config(n, true, "UTC"), expect: "Set maintenance monitors"},
		{fail: refuse("deleteMaintenance"), config: config(n, true, "UTC"), destroy: true, expect: "Delete maintenance"},
		{config: config(n, true, "UTC")},
	})
}

func TestRelayStatusPage(t *testing.T) {
	n := name("relay-page")
	config := func(title string) string {
		return hcl(`
resource "uptimekuma_status_page" "p" {
  slug  = %q
  title = %q
}
`, n, title)
	}

	relayTest(t, []failure{
		{fail: refuse("saveStatusPage"), config: config("a"), expect: "Create status page"},
		{config: config("a")},
		{fail: func(r *kumatest.Relay) { r.RefuseHTTP() }, config: config("a"), expect: "Read status page"},
		{fail: refuse("getStatusPage"), config: config("a"), expect: "Read status page"},
		{fail: refuse("saveStatusPage"), config: config("b"), expect: "Update status page"},
		{fail: refuse("deleteStatusPage"), config: config("a"), destroy: true, expect: "Delete status page"},
		{config: config("a")},
	})
}

func TestRelayStatusPageReadBack(t *testing.T) {
	n := name("relay-page-new")

	relayTest(t, []failure{
		{
			fail: func(r *kumatest.Relay) { r.RefuseHTTP() },
			config: hcl(`
resource "uptimekuma_status_page" "p" {
  slug  = %[1]q
  title = %[1]q
}
`, n),
			expect: "Read status page",
		},
		{config: hcl(`
resource "uptimekuma_status_page" "p" {
  slug  = %[1]q
  title = %[1]q
}
`, n)},
	})
}

func TestRelayDataSources(t *testing.T) {
	n := name("relay-data")

	// A monitor the configuration only looks up.
	c := kumatest.Client(t)

	id, err := c.AddMonitor(context.Background(), map[string]any{"name": n, "type": "push", "active": false})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.DeleteMonitor(context.Background(), id) })

	lookup := func(kind, key, value string) string {
		return hcl(`
data "uptimekuma_%s" "x" {
  %s = %q
}
`, kind, key, value)
	}

	relayTest(t, []failure{
		{fail: refuse("getMonitor"), config: lookup("monitor", "name", n), expect: "Read monitor"},
		{fail: lockOut, config: lookup("monitor", "name", n), expect: "Read monitors"},
		{fail: lockOut, config: lookup("notification", "name", n), expect: "Read notifications"},
		{fail: lockOut, config: lookup("docker_host", "name", n), expect: "Read Docker hosts"},
		{config: lookup("monitor", "name", n)},
	})
}
