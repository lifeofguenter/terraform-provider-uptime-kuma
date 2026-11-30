resource "uptimekuma_docker_host" "local" {
  name          = "Local Docker"
  docker_type   = "socket"
  docker_daemon = "/var/run/docker.sock"
}

resource "uptimekuma_monitor" "web_container" {
  name             = "web container"
  type             = "docker"
  docker_container = "web"
  docker_host_id   = uptimekuma_docker_host.local.id
}
