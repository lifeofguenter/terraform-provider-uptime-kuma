# Every resource and data source, as a user would write them, against the
# provider binary under test.
terraform {
  required_providers {
    uptimekuma = {
      source = "lifeofguenter/uptime-kuma"
    }
  }
}

variable "prefix" {
  type = string
}

# The address and login come from UPTIME_KUMA_URL, UPTIME_KUMA_USERNAME and
# UPTIME_KUMA_PASSWORD.
provider "uptimekuma" {}

resource "uptimekuma_tag" "env" {
  name  = "${var.prefix}-env"
  color = "#2563eb"
}

resource "uptimekuma_notification" "hook" {
  name = "${var.prefix}-hook"
  type = "webhook"
  config = jsonencode({
    webhookURL         = "https://hooks.example.com/kuma"
    webhookContentType = "json"
  })
}

resource "uptimekuma_proxy" "egress" {
  protocol = "http"
  host     = "${var.prefix}.proxy.example.com"
  port     = 3128
  username = "kuma"
  password = "secret"
}

resource "uptimekuma_docker_host" "local" {
  name          = "${var.prefix}-docker"
  docker_type   = "socket"
  docker_daemon = "/var/run/docker.sock"
}

resource "uptimekuma_remote_browser" "chrome" {
  name = "${var.prefix}-chrome"
  url  = "ws://chrome.example.com:3000/chrome/playwright"
}

resource "uptimekuma_monitor" "group" {
  name = "${var.prefix}-group"
  type = "group"
}

resource "uptimekuma_monitor" "web" {
  name                  = "${var.prefix}-web"
  type                  = "http"
  url                   = "https://example.com"
  accepted_status_codes = ["200-299", "301"]
  headers               = jsonencode({ "X-Probe" = "e2e" })
  parent_id             = uptimekuma_monitor.group.id
  proxy_id              = uptimekuma_proxy.egress.id
  notification_ids      = [uptimekuma_notification.hook.id]
  active                = false

  tags = [
    { tag_id = uptimekuma_tag.env.id, value = "e2e" },
  ]
}

resource "uptimekuma_monitor" "push" {
  name = "${var.prefix}-push"
  type = "push"
}

resource "uptimekuma_monitor" "container" {
  name             = "${var.prefix}-container"
  type             = "docker"
  docker_container = "web"
  docker_host_id   = uptimekuma_docker_host.local.id
  active           = false
}

resource "uptimekuma_monitor" "browser" {
  name              = "${var.prefix}-browser"
  type              = "real-browser"
  url               = "https://example.com"
  remote_browser_id = uptimekuma_remote_browser.chrome.id
  active            = false
}

resource "uptimekuma_status_page" "public" {
  slug         = var.prefix
  title        = "${var.prefix} status"
  description  = "End-to-end test page"
  domain_names = ["${var.prefix}.status.example.com"]

  groups = [
    {
      name = "Services"
      monitors = [
        { id = uptimekuma_monitor.push.id },
        { id = uptimekuma_monitor.web.id, send_url = true, url = "https://docs.example.com" },
      ]
    },
  ]
}

resource "uptimekuma_maintenance" "window" {
  title           = "${var.prefix}-window"
  strategy        = "single"
  start_date      = "2099-03-01T22:00:00Z"
  end_date        = "2099-03-02T00:00:00Z"
  monitor_ids     = [uptimekuma_monitor.web.id]
  status_page_ids = [uptimekuma_status_page.public.id]
}

resource "uptimekuma_api_key" "metrics" {
  name = "${var.prefix}-metrics"
}

data "uptimekuma_monitor" "push" {
  name = uptimekuma_monitor.push.name
}

data "uptimekuma_notification" "hook" {
  id = uptimekuma_notification.hook.id
}

data "uptimekuma_tag" "env" {
  name = uptimekuma_tag.env.name
}

data "uptimekuma_docker_host" "local" {
  name = uptimekuma_docker_host.local.name
}

data "uptimekuma_status_page" "public" {
  slug = uptimekuma_status_page.public.slug
}

output "web_id" {
  value = uptimekuma_monitor.web.id
}

output "push_token" {
  value     = data.uptimekuma_monitor.push.push_token
  sensitive = true
}

output "api_key" {
  value     = uptimekuma_api_key.metrics.key
  sensitive = true
}

output "slug" {
  value = data.uptimekuma_status_page.public.slug
}

output "lookups" {
  value = {
    notification = data.uptimekuma_notification.hook.type
    tag          = data.uptimekuma_tag.env.color
    docker_host  = data.uptimekuma_docker_host.local.docker_daemon
  }
}
