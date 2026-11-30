package provider

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kumatest"
)

// The acceptance tests run against the instance internal/kumatest points
// at, by default the one docker-compose.test.yml starts, so a plain go test
// runs them.
func TestMain(m *testing.M) {
	cfg := kumatest.Config()

	for key, value := range map[string]string{
		"TF_ACC":    "1",
		EnvURL:      cfg.URL,
		EnvUsername: cfg.Username,
		EnvPassword: cfg.Password,
	} {
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}

	os.Exit(m.Run())
}

var protoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	TypeName: providerserver.NewProtocol6WithError(New("test")()),
}

func preCheck(t *testing.T) {
	t.Helper()
	kumatest.Require(t)
}

// name returns a name no other test run uses.
func name(prefix string) string {
	return prefix + "-" + acctest.RandString(8)
}

func hcl(format string, args ...any) string {
	return strings.TrimSpace(fmt.Sprintf(format, args...))
}
