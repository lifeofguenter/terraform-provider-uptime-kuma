data "uptimekuma_notification" "ops" {
  name = "Ops Slack"
}

resource "uptimekuma_monitor" "website" {
  name             = "Website"
  type             = "http"
  url              = "https://www.example.com"
  notification_ids = [data.uptimekuma_notification.ops.id]
}
