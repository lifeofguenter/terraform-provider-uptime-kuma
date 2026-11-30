package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Not parallel: apply_existing turns the notification on for every monitor
// on the instance, the other tests' monitors included. Go runs the parallel
// tests of a package only after the others.
func TestAccNotification(t *testing.T) {
	n := name("notification")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_notification" "n" {
  name = %q
  type = "ntfy"
  config = jsonencode({
    ntfyserverurl = "https://ntfy.sh"
    ntfytopic     = "kuma-alerts"
    ntfyPriority  = 5
  })
}

data "uptimekuma_notification" "n" {
  id = uptimekuma_notification.n.id
}

data "uptimekuma_notification" "by_name" {
  name = uptimekuma_notification.n.name
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_notification.n", "name", n),
					resource.TestCheckResourceAttr("uptimekuma_notification.n", "type", "ntfy"),
					resource.TestCheckResourceAttr("uptimekuma_notification.n", "is_default", "false"),
					resource.TestCheckResourceAttrPair("data.uptimekuma_notification.n", "name", "uptimekuma_notification.n", "name"),
					resource.TestCheckResourceAttr("data.uptimekuma_notification.n", "type", "ntfy"),
					resource.TestCheckResourceAttrPair("data.uptimekuma_notification.by_name", "id", "uptimekuma_notification.n", "id"),
				),
			},
			{
				ResourceName:            "uptimekuma_notification.n",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config"},
			},
			{
				Config: hcl(`
resource "uptimekuma_notification" "n" {
  name           = "%s-default"
  type           = "ntfy"
  is_default     = true
  apply_existing = true
  config = jsonencode({
    ntfyPriority  = 3
    ntfytopic     = "kuma-alerts-2"
    ntfyserverurl = "https://ntfy.sh"
  })
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_notification.n", "is_default", "true"),
					resource.TestCheckResourceAttr("uptimekuma_notification.n", "apply_existing", "true"),
				),
			},
		},
	})
}
