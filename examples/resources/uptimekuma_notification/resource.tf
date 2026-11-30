resource "uptimekuma_notification" "ops" {
  name = "Ops Slack"
  type = "slack"

  config = jsonencode({
    slackwebhookURL = var.slack_webhook_url
    slackchannel    = "#ops"
  })
}

resource "uptimekuma_notification" "pager" {
  name = "Pager"
  type = "webhook"

  config = jsonencode({
    webhookURL         = "https://pager.example.com/hooks/kuma"
    webhookContentType = "json"
  })
}

variable "slack_webhook_url" {
  type      = string
  sensitive = true
}
