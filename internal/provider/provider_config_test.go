package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const lookup = `
data "uptimekuma_tag" "t" {
  name = "does-not-matter"
}
`

func TestProviderNeedsURL(t *testing.T) {
	t.Setenv(EnvURL, "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      lookup,
				ExpectError: regexp.MustCompile(`Missing url`),
			},
			{
				Config:      `provider "uptimekuma" { url = "kuma.example.com" }` + lookup,
				ExpectError: regexp.MustCompile(`scheme must be http or https`),
			},
			{
				Config: `
resource "terraform_data" "seed" {
  input = "seed"
}

provider "uptimekuma" {
  url     = "http://${terraform_data.seed.output}.example.com"
  headers = { X-Seed = terraform_data.seed.output }
}
` + lookup,
				ExpectError: regexp.MustCompile(`(?s)Unknown url.*Unknown headers`),
				PlanOnly:    true,
			},
		},
	})
}

func TestProviderLoginFails(t *testing.T) {
	preCheck(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "uptimekuma" {
  password             = "wrong-password"
  insecure_skip_verify = true
  headers              = { X-Test = "1" }
}
` + lookup,
				ExpectError: regexp.MustCompile(`incorrect username or password`),
			},
		},
	})
}

func TestDataSourceLookups(t *testing.T) {
	n := name("lookup")

	tags := hcl(`
resource "uptimekuma_tag" "a" {
  name  = %[1]q
  color = "#111111"
}

resource "uptimekuma_tag" "b" {
  name  = %[1]q
  color = "#222222"
}
`, n)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "uptimekuma_tag" "t" {
  id   = 1
  name = "x"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config: hcl(`
data "uptimekuma_monitor" "m" {
  name = %q
}
`, n),
				ExpectError: regexp.MustCompile(`No monitor found`),
			},
			{
				Config: hcl(`
data "uptimekuma_notification" "n" {
  name = %q
}
`, n),
				ExpectError: regexp.MustCompile(`No notification found`),
			},
			{
				Config: hcl(`
data "uptimekuma_docker_host" "d" {
  id = 999999
}
`),
				ExpectError: regexp.MustCompile(`No Docker host found`),
			},
			{
				Config: hcl(`
data "uptimekuma_status_page" "p" {
  slug = %q
}
`, n),
				ExpectError: regexp.MustCompile(`not found`),
			},
			{
				Config: tags + "\n\n" + hcl(`
data "uptimekuma_tag" "dup" {
  name       = %[1]q
  depends_on = [uptimekuma_tag.a, uptimekuma_tag.b]
}
`, n),
				ExpectError: regexp.MustCompile(`2 tags have name`),
			},
			{
				Config: tags,
			},
		},
	})
}
