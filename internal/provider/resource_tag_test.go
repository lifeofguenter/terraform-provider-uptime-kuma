package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccTag(t *testing.T) {
	n := name("tag")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_tag" "t" {
  name  = %q
  color = "#2563eb"
}

data "uptimekuma_tag" "by_name" {
  name = uptimekuma_tag.t.name
}

data "uptimekuma_tag" "by_id" {
  id = uptimekuma_tag.t.id
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_tag.t", "name", n),
					resource.TestCheckResourceAttr("uptimekuma_tag.t", "color", "#2563eb"),
					resource.TestCheckResourceAttrSet("uptimekuma_tag.t", "id"),
					resource.TestCheckResourceAttrPair("data.uptimekuma_tag.by_name", "id", "uptimekuma_tag.t", "id"),
					resource.TestCheckResourceAttr("data.uptimekuma_tag.by_name", "color", "#2563eb"),
					resource.TestCheckResourceAttr("data.uptimekuma_tag.by_id", "name", n),
				),
			},
			{
				ResourceName:      "uptimekuma_tag.t",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hcl(`
resource "uptimekuma_tag" "t" {
  name  = "%s-renamed"
  color = "#dc2626"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_tag.t", "name", n+"-renamed"),
					resource.TestCheckResourceAttr("uptimekuma_tag.t", "color", "#dc2626"),
				),
			},
		},
	})
}
