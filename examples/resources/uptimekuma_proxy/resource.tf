resource "uptimekuma_proxy" "egress" {
  protocol = "http"
  host     = "proxy.example.com"
  port     = 3128
  username = "kuma"
  password = var.proxy_password
}

variable "proxy_password" {
  type      = string
  sensitive = true
}
