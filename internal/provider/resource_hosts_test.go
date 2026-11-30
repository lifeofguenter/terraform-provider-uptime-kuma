package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccProxy(t *testing.T) {
	n := name("proxy")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_proxy" "p" {
  protocol = "http"
  host     = "%s.proxy.example.com"
  port     = 3128
}

resource "uptimekuma_monitor" "m" {
  name     = %[1]q
  type     = "http"
  url      = "https://example.com"
  proxy_id = uptimekuma_proxy.p.id
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_proxy.p", "port", "3128"),
					resource.TestCheckNoResourceAttr("uptimekuma_proxy.p", "username"),
					resource.TestCheckResourceAttrPair("uptimekuma_monitor.m", "proxy_id", "uptimekuma_proxy.p", "id"),
				),
			},
			{
				ResourceName:            "uptimekuma_proxy.p",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"apply_existing"},
			},
			{
				Config: hcl(`
resource "uptimekuma_proxy" "p" {
  protocol = "socks5"
  host     = "%s.proxy.example.com"
  port     = 1080
  username = "kuma"
  password = "secret"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_proxy.p", "protocol", "socks5"),
					resource.TestCheckResourceAttr("uptimekuma_proxy.p", "username", "kuma"),
					resource.TestCheckResourceAttr("uptimekuma_proxy.p", "password", "secret"),
				),
			},
		},
	})
}

func TestAccDockerHost(t *testing.T) {
	n := name("docker")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_docker_host" "h" {
  name          = %q
  docker_type   = "socket"
  docker_daemon = "/var/run/docker.sock"
}

resource "uptimekuma_monitor" "m" {
  name             = %[1]q
  type             = "docker"
  docker_container = "web"
  docker_host_id   = uptimekuma_docker_host.h.id
}

data "uptimekuma_docker_host" "h" {
  name = uptimekuma_docker_host.h.name
}

data "uptimekuma_docker_host" "by_id" {
  id = uptimekuma_docker_host.h.id
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_docker_host.h", "docker_type", "socket"),
					resource.TestCheckResourceAttrPair("uptimekuma_monitor.m", "docker_host_id", "uptimekuma_docker_host.h", "id"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.m", "docker_container", "web"),
					resource.TestCheckResourceAttrPair("data.uptimekuma_docker_host.h", "id", "uptimekuma_docker_host.h", "id"),
					resource.TestCheckResourceAttr("data.uptimekuma_docker_host.by_id", "name", n),
				),
			},
			{
				ResourceName:      "uptimekuma_docker_host.h",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hcl(`
resource "uptimekuma_docker_host" "h" {
  name          = %q
  docker_type   = "tcp"
  docker_daemon = "tcp://docker.example.com:2375"
}
`, n),
				Check: resource.TestCheckResourceAttr("uptimekuma_docker_host.h", "docker_daemon", "tcp://docker.example.com:2375"),
			},
		},
	})
}

func TestAccRemoteBrowser(t *testing.T) {
	n := name("browser")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_remote_browser" "b" {
  name = %q
  url  = "ws://chrome.example.com:3000/chrome/playwright"
}
`, n),
				Check: resource.TestCheckResourceAttr("uptimekuma_remote_browser.b", "name", n),
			},
			{
				ResourceName:      "uptimekuma_remote_browser.b",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hcl(`
resource "uptimekuma_remote_browser" "b" {
  name = "%s-2"
  url  = "ws://chrome2.example.com:3000/chrome/playwright"
}
`, n),
				Check: resource.TestCheckResourceAttr("uptimekuma_remote_browser.b", "url", "ws://chrome2.example.com:3000/chrome/playwright"),
			},
		},
	})
}
