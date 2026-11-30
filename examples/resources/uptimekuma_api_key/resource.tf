resource "uptimekuma_api_key" "prometheus" {
  name    = "Prometheus"
  expires = "2027-12-31T23:59:59Z"
}

# Prometheus scrapes /metrics with any user name and the key as password.
output "metrics_password" {
  value     = uptimekuma_api_key.prometheus.key
  sensitive = true
}
