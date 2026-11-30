resource "uptimekuma_status_page" "public" {
  slug         = "status"
  title        = "Example status"
  description  = "Live state of our services."
  domain_names = ["status.example.com"]

  groups = [
    {
      name = "Services"
      monitors = [
        { id = uptimekuma_monitor.website.id, send_url = true },
        { id = uptimekuma_monitor.api.id },
      ]
    },
  ]
}
