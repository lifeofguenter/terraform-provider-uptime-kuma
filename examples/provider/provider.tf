terraform {
  required_providers {
    uptimekuma = {
      source = "lifeofguenter/uptime-kuma"
    }
  }
}

# The password from UPTIME_KUMA_PASSWORD, kept out of the configuration.
provider "uptimekuma" {
  url      = "https://status.example.com"
  username = "admin"
}
