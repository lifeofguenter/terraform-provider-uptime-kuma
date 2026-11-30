resource "uptimekuma_maintenance" "db_upgrade" {
  title       = "Database upgrade"
  description = "The shop is read only during the upgrade."
  strategy    = "single"
  start_date  = "2027-03-01T22:00:00Z"
  end_date    = "2027-03-02T00:00:00Z"

  monitor_ids     = [uptimekuma_monitor.db.id]
  status_page_ids = [uptimekuma_status_page.public.id]
}

resource "uptimekuma_maintenance" "weekly" {
  title      = "Weekly patching"
  strategy   = "recurring-weekday"
  weekdays   = [0] # Sunday
  start_time = "03:00"
  end_time   = "04:00"
  timezone   = "Europe/Berlin"

  monitor_ids = [uptimekuma_monitor.db.id]
}
