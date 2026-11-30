resource "uptimekuma_monitor" "website" {
  name     = "Website"
  type     = "http"
  url      = "https://www.example.com"
  interval = 60

  accepted_status_codes = ["200-299", "301"]
  expiry_notification   = true

  notification_ids = [uptimekuma_notification.ops.id]

  tags = [
    { tag_id = uptimekuma_tag.env.id, value = "production" },
  ]
}

resource "uptimekuma_monitor" "api" {
  name               = "API health"
  type               = "json-query"
  url                = "https://api.example.com/health"
  json_path          = "status"
  json_path_operator = "=="
  expected_value     = "ok"
  headers            = jsonencode({ Accept = "application/json" })
}

resource "uptimekuma_monitor" "backups" {
  name     = "Nightly backup"
  type     = "push"
  interval = 86400
}

# The address the backup job calls when it finishes.
output "backup_push_url" {
  value     = "https://status.example.com/api/push/${uptimekuma_monitor.backups.push_token}?status=up"
  sensitive = true
}

resource "uptimekuma_monitor" "servers" {
  name = "Servers"
  type = "group"
}

resource "uptimekuma_monitor" "db" {
  name      = "Database"
  type      = "port"
  hostname  = "db.internal.example.com"
  port      = 5432
  parent_id = uptimekuma_monitor.servers.id
}
