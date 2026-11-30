package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccAPIKey(t *testing.T) {
	n := name("key")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_api_key" "k" {
  name    = %q
  expires = "2099-01-02T03:04:00+02:00"
}

resource "uptimekuma_api_key" "forever" {
  name   = "%[1]s-forever"
  active = false
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("uptimekuma_api_key.k", "key", regexp.MustCompile(`^uk[0-9]+_.{40}$`)),
					resource.TestCheckResourceAttr("uptimekuma_api_key.k", "expires", "2099-01-02T03:04:00+02:00"),
					resource.TestCheckResourceAttr("uptimekuma_api_key.k", "status", "active"),
					resource.TestCheckResourceAttrSet("uptimekuma_api_key.k", "created_date"),
					resource.TestCheckNoResourceAttr("uptimekuma_api_key.forever", "expires"),
					resource.TestCheckResourceAttr("uptimekuma_api_key.forever", "status", "inactive"),
				),
			},
			{
				ResourceName:            "uptimekuma_api_key.forever",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"key"},
			},
			{
				Config: hcl(`
resource "uptimekuma_api_key" "k" {
  name    = %q
  expires = "2099-01-02T03:04:00+02:00"
  active  = false
}

resource "uptimekuma_api_key" "forever" {
  name = "%[1]s-forever"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_api_key.k", "status", "inactive"),
					resource.TestCheckResourceAttrSet("uptimekuma_api_key.k", "key"),
					resource.TestCheckResourceAttr("uptimekuma_api_key.forever", "status", "active"),
				),
			},
		},
	})
}
