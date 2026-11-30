package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccMonitor_types(t *testing.T) {
	n := name("types")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: hcl(`
resource "uptimekuma_monitor" "dns" {
  name               = "%[1]s-dns"
  type               = "dns"
  hostname           = "example.com"
  port               = 53
  dns_resolve_type   = "AAAA"
  dns_resolve_server = "9.9.9.9"
  conditions = jsonencode([
    { type = "expression", andOr = "and", variable = "record", operator = "contains", value = "2606" },
  ])
}

resource "uptimekuma_monitor" "json" {
  name               = "%[1]s-json"
  type               = "json-query"
  url                = "https://example.com/status.json"
  json_path          = "status"
  json_path_operator = "=="
  expected_value     = "ok"
  headers            = <<-EOT
    {
      "Accept": "application/json"
    }
  EOT
  auth_method        = "basic"
  basic_auth_user    = "probe"
  basic_auth_pass    = "secret"
}

resource "uptimekuma_monitor" "kafka" {
  name                        = "%[1]s-kafka"
  type                        = "kafka-producer"
  kafka_producer_topic        = "health"
  kafka_producer_message      = "ping"
  kafka_producer_brokers      = ["kafka-1:9092", "kafka-2:9092"]
  kafka_producer_ssl          = true
  kafka_producer_sasl_options = jsonencode({ mechanism = "plain", username = "u", password = "p" })
}

resource "uptimekuma_monitor" "ping" {
  name                     = "%[1]s-ping"
  type                     = "ping"
  hostname                 = "192.0.2.1"
  packet_size              = 64
  ping_count               = 3
  ping_per_request_timeout = 1
  ping_numeric             = false
  upside_down              = true
}

resource "uptimekuma_monitor" "mqtt" {
  name                 = "%[1]s-mqtt"
  type                 = "mqtt"
  hostname             = "mqtt.example.com"
  port                 = 1883
  mqtt_topic           = "health"
  mqtt_success_message = "up"
  mqtt_username        = "probe"
  mqtt_password        = "secret"
}
`, n),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimekuma_monitor.dns", "port", "53"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.dns", "dns_resolve_type", "AAAA"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.json", "json_path", "status"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.json", "basic_auth_user", "probe"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.kafka", "kafka_producer_brokers.#", "2"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.kafka", "kafka_producer_ssl", "true"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.ping", "ping_count", "3"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.ping", "ping_numeric", "false"),
					resource.TestCheckResourceAttr("uptimekuma_monitor.mqtt", "mqtt_topic", "health"),
					resource.TestCheckNoResourceAttr("uptimekuma_monitor.mqtt", "url"),
				),
			},
			{
				ResourceName:      "uptimekuma_monitor.json",
				ImportState:       true,
				ImportStateVerify: true,
				// Imported JSON is the server's text, not the configuration's layout.
				ImportStateVerifyIgnore: []string{"headers"},
			},
			{
				ResourceName:      "uptimekuma_monitor.dns",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
