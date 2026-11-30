package main

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

func TestMainExitsWithTheCode(t *testing.T) {
	var code int

	oldExit, oldArgs := osExit, os.Args
	osExit = func(c int) { code = c }
	os.Args = []string{"terraform-provider-uptime-kuma", "-no-such-flag"}

	t.Cleanup(func() { osExit, os.Args = oldExit, oldArgs })

	main()

	if code != 2 {
		t.Fatalf("exit code %d for an unknown flag, want 2", code)
	}
}

// The real serving is the binary end-to-end test's (e2e/): here, what
// dispatch hands to it.
func TestDispatchServes(t *testing.T) {
	var got providerserver.ServeOpts

	old := serve
	serve = func(_ context.Context, newProvider func() provider.Provider, opts providerserver.ServeOpts) error {
		got = opts

		var meta provider.MetadataResponse
		newProvider().Metadata(context.Background(), provider.MetadataRequest{}, &meta)

		if meta.Version != version {
			return errors.New("provider built for version " + meta.Version)
		}

		return nil
	}

	t.Cleanup(func() { serve = old })

	if code := dispatch(context.Background(), []string{"-debug"}); code != 0 {
		t.Fatalf("exit code %d, want 0", code)
	}

	if got.Address != "registry.terraform.io/lifeofguenter/uptime-kuma" || !got.Debug {
		t.Fatalf("served with %+v", got)
	}
}

func TestDispatchReportsAServeError(t *testing.T) {
	old := serve
	serve = func(context.Context, func() provider.Provider, providerserver.ServeOpts) error {
		return errors.New("no plugin protocol")
	}

	t.Cleanup(func() { serve = old })

	if code := dispatch(context.Background(), nil); code != 1 {
		t.Fatalf("exit code %d, want 1", code)
	}
}
