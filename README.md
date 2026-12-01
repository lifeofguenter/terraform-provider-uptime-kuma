# terraform-provider-uptime-kuma

[![ci](https://github.com/lifeofguenter/terraform-provider-uptime-kuma/actions/workflows/ci.yml/badge.svg)](https://github.com/lifeofguenter/terraform-provider-uptime-kuma/actions/workflows/ci.yml)
[![Coverage Status](https://coveralls.io/repos/github/lifeofguenter/terraform-provider-uptime-kuma/badge.svg?branch=main)](https://coveralls.io/github/lifeofguenter/terraform-provider-uptime-kuma?branch=main)

Terraform provider for [Uptime Kuma](https://github.com/louislam/uptime-kuma) 2.
Needs Terraform 1.0 or later.

| Resources | Data sources |
| :--- | :--- |
| `uptimekuma_monitor` (every monitor type) | `uptimekuma_monitor` |
| `uptimekuma_notification` | `uptimekuma_notification` |
| `uptimekuma_tag` | `uptimekuma_tag` |
| `uptimekuma_status_page` | `uptimekuma_status_page` |
| `uptimekuma_maintenance` | `uptimekuma_docker_host` |
| `uptimekuma_docker_host` | |
| `uptimekuma_proxy` | |
| `uptimekuma_remote_browser` | |
| `uptimekuma_api_key` | |

Documentation: [registry.terraform.io/providers/lifeofguenter/uptime-kuma](https://registry.terraform.io/providers/lifeofguenter/uptime-kuma/latest/docs), generated into [docs/](docs/).

## Usage

```terraform
terraform {
  required_providers {
    uptimekuma = {
      source = "lifeofguenter/uptime-kuma"
    }
  }
}

provider "uptimekuma" {
  url      = "https://status.example.com"
  username = "admin"
  # password from UPTIME_KUMA_PASSWORD
}

resource "uptimekuma_monitor" "website" {
  name = "Website"
  type = "http"
  url  = "https://www.example.com"
}
```

The local name is `uptimekuma`, as in the resource names. Under any other
local name, every resource needs a `provider` argument.

### Login

Uptime Kuma has no REST API for its configuration: its web interface changes
everything over Socket.IO, after a login with username and password, and so
does this provider. The
[API keys](https://github.com/louislam/uptime-kuma/wiki/Prometheus-API-Keys)
only open the Prometheus `/metrics` endpoint, so they cannot be used here;
`uptimekuma_api_key` creates them for Prometheus.

A user with two-factor authentication needs `totp_secret`. On an instance with
authentication disabled, leave out `username` and `password`.

The server allows 20 logins a minute. Each Terraform command logs in once.

## Development

Needs Go (the version in `go.mod`), Terraform and Docker.

| | |
| :--- | :--- |
| `make build` | Build the provider |
| `make test` | Unit and acceptance tests |
| `make cover` | Tests gated at 100% coverage, writing `coverage.out` |
| `make e2e` | Build the provider binary and apply, plan, import and destroy `e2e/testdata/main.tf` with the `terraform` CLI |
| `make lint` | gofmt, go vet, staticcheck, `terraform fmt` of the Terraform files |
| `make docs` | Generate `docs/` from the schema and `examples/` |
| `make test-down` | Remove the tests' Uptime Kuma |

The tests run against the Uptime Kuma in `docker-compose.test.yml` on
`127.0.0.1:3911`, which `make test`, `make cover` and `make e2e` start. They
create the first user on a fresh instance. A run of `make e2e` logs in six
times and the other tests about five, so repeating them within a minute
reaches the server's limit of 20 logins ("Too frequently, try again later"). `UPTIME_KUMA_TEST_URL`,
`UPTIME_KUMA_TEST_USERNAME` and `UPTIME_KUMA_TEST_PASSWORD` point them at
another one: they create and delete objects there, and
`uptimekuma_notification`'s test turns a notification on for every monitor.

To try a local build, `make install` and point Terraform at it in
`~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "lifeofguenter/uptime-kuma" = "/path/to/go/bin"
  }
  direct {}
}
```

## Releases

A `v*` tag (`git tag v0.1.0 && git push --tags`) runs `.github/workflows/release.yml`:
GoReleaser builds every platform and publishes a GitHub release with the zips,
the `SHA256SUMS`, its signature and the registry manifest. The registry picks
the release up from there.

Once, before the first release:

1. Create a GPG key (RSA or DSA; the registry does not take ECC keys) and add
   its ASCII-armoured private key and passphrase as the repository secrets
   `GPG_PRIVATE_KEY` and `PASSPHRASE`.
2. On registry.terraform.io, add the public key under *User Settings, Signing
   Keys*, then *Publish, Provider* and pick this repository.

## Licence

[MPL-2.0](LICENSE)
