// Command terraform-provider-uptime-kuma is the Terraform provider for
// Uptime Kuma.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	// Time zone names work on systems without a zone database.
	_ "time/tzdata"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/provider"
)

// Set by the release build.
var version = "dev"

//go:generate go tool tfplugindocs generate --provider-name uptimekuma --rendered-provider-name "Uptime Kuma"

// Swapped out by tests, so main itself is exercisable.
var (
	osExit = os.Exit
	serve  = providerserver.Serve
)

func main() {
	osExit(dispatch(context.Background(), os.Args[1:]))
}

// dispatch serves the provider until Terraform is done with it and returns
// the exit code.
func dispatch(ctx context.Context, args []string) int {
	flags := flag.NewFlagSet("terraform-provider-uptime-kuma", flag.ContinueOnError)
	debug := flags.Bool("debug", false, "start the provider for a debugger")

	if err := flags.Parse(args); err != nil {
		return 2
	}

	err := serve(ctx, provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/lifeofguenter/uptime-kuma",
		Debug:   *debug,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}

	return 0
}
