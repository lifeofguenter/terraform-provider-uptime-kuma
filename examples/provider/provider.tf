terraform {
  required_providers {
    uptimekuma = {
      source = "lifeofguenter/uptimekuma"
    }
  }
}

# The password from UPTIME_KUMA_PASSWORD, kept out of the configuration.
provider "uptimekuma" {
  url      = "https://status.example.com"
  username = "admin"
}
