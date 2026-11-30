// Command terraform-provider-uptime-kuma is the Terraform provider for
// Uptime Kuma.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	// Time zone names work on systems without a zone database.
	_ "time/tzdata"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/provider"
)

// Set by the release build.
var version = "dev"

//go:generate go tool tfplugindocs generate --provider-name uptimekuma --rendered-provider-name "Uptime Kuma"

func main() {
	var debug bool

	flag.BoolVar(&debug, "debug", false, "start the provider for a debugger")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/lifeofguenter/uptime-kuma",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
