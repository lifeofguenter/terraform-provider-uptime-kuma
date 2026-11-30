//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kumatest"
)

// TestBinary builds the provider as it is released and drives it with the
// terraform CLI: apply, a plan that must be empty, import, destroy. What the
// binary created is then checked from the outside: over the API, and over
// HTTP where Uptime Kuma serves it.
func TestBinary(t *testing.T) {
	cfg := kumatest.Require(t)

	terraform, err := exec.LookPath("terraform")
	if err != nil {
		if os.Getenv(kumatest.EnvStrict) != "" {
			t.Fatal("terraform is not on PATH")
		}

		t.Skip("terraform is not on PATH")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	work := filepath.Join(dir, "work")

	run(t, "", nil, "go", "build", "-trimpath", "-o", filepath.Join(bin, "terraform-provider-uptime-kuma"), "..")

	tfrc := filepath.Join(dir, "terraform.rc")
	writeFile(t, tfrc, fmt.Sprintf(`provider_installation {
  dev_overrides {
    "lifeofguenter/uptime-kuma" = %q
  }
  direct {}
}
`, bin))

	config, err := os.ReadFile("testdata/main.tf")
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(work, "main.tf"), string(config))

	prefix := "e2e-" + acctest.RandString(8)
	env := append(os.Environ(),
		"TF_CLI_CONFIG_FILE="+tfrc,
		"TF_IN_AUTOMATION=1",
		"CHECKPOINT_DISABLE=1",
		"TF_VAR_prefix="+prefix,
		"UPTIME_KUMA_URL="+cfg.URL,
		"UPTIME_KUMA_USERNAME="+cfg.Username,
		"UPTIME_KUMA_PASSWORD="+cfg.Password,
	)

	tf := func(args ...string) string {
		t.Helper()

		return run(t, work, env, terraform, args...)
	}

	destroyed := false

	t.Cleanup(func() {
		if !destroyed {
			_, _ = command(work, env, terraform, "destroy", "-auto-approve", "-input=false", "-no-color")
		}
	})

	tf("apply", "-auto-approve", "-input=false", "-no-color")
	planIsEmpty(t, work, env, terraform)

	var outputs map[string]struct {
		Value json.RawMessage `json:"value"`
	}

	if err := json.Unmarshal([]byte(tf("output", "-json")), &outputs); err != nil {
		t.Fatalf("terraform output: %v", err)
	}

	var (
		webID             int64
		pushToken, apiKey string
		slug              string
		lookups           map[string]string
	)

	for name, target := range map[string]any{
		"web_id": &webID, "push_token": &pushToken, "api_key": &apiKey, "slug": &slug, "lookups": &lookups,
	} {
		if err := json.Unmarshal(outputs[name].Value, target); err != nil {
			t.Fatalf("output %s: %v", name, err)
		}
	}

	if lookups["notification"] != "webhook" || lookups["tag"] != "#2563eb" || lookups["docker_host"] != "/var/run/docker.sock" {
		t.Errorf("data source lookups = %v", lookups)
	}

	// What the binary created, seen through the API.
	c := kumatest.Client(t)
	ctx := context.Background()

	m, err := c.GetMonitor(ctx, webID)
	if err != nil {
		t.Fatalf("web monitor: %v", err)
	}

	if m.String("name") != prefix+"-web" || string(m["active"]) != "false" || len(m.Tags()) != 1 || len(m.NotificationIDs()) != 1 {
		t.Errorf("web monitor: name %q active %s tags %d notifications %d",
			m.String("name"), m["active"], len(m.Tags()), len(m.NotificationIDs()))
	}

	// The API key opens /metrics, and only the right key does.
	if code := get(t, cfg.URL+"/metrics", "e2e", apiKey); code != http.StatusOK {
		t.Errorf("/metrics with the created key: HTTP %d", code)
	}

	if code := get(t, cfg.URL+"/metrics", "e2e", apiKey+"x"); code != http.StatusUnauthorized {
		t.Errorf("/metrics with a wrong key: HTTP %d", code)
	}

	// The push token reaches the push monitor.
	if code := get(t, cfg.URL+"/api/push/"+pushToken+"?status=up&msg=e2e", "", ""); code != http.StatusOK {
		t.Errorf("push: HTTP %d", code)
	}

	// The status page is public, with its group.
	page := body(t, cfg.URL+"/api/status-page/"+slug)
	if !strings.Contains(page, `"name":"Services"`) || !strings.Contains(page, "https://docs.example.com") {
		t.Errorf("status page data: %s", page)
	}

	// Import what the state forgets; the plan must stay empty. Not the API
	// key: an imported key has no key, so its output would change.
	tf("state", "rm", "uptimekuma_monitor.web", "uptimekuma_status_page.public")
	tf("import", "-input=false", "-no-color", "uptimekuma_monitor.web", fmt.Sprint(webID))
	tf("import", "-input=false", "-no-color", "uptimekuma_status_page.public", slug)
	planIsEmpty(t, work, env, terraform)

	tf("destroy", "-auto-approve", "-input=false", "-no-color")
	destroyed = true

	if _, err := c.GetMonitor(ctx, webID); !errors.Is(err, kuma.ErrNotFound) {
		t.Errorf("web monitor after destroy: %v", err)
	}

	if _, _, err := c.GetStatusPage(ctx, slug); !errors.Is(err, kuma.ErrNotFound) {
		t.Errorf("status page after destroy: %v", err)
	}
}

// planIsEmpty fails the test when terraform plans any change.
func planIsEmpty(t *testing.T, dir string, env []string, terraform string) {
	t.Helper()

	out, err := command(dir, env, terraform, "plan", "-detailed-exitcode", "-input=false", "-no-color")

	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		t.Fatalf("plan is not empty:\n%s", out)
	}

	if err != nil {
		t.Fatalf("terraform plan: %v\n%s", err, out)
	}
}

func command(dir string, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env

	out, err := cmd.CombinedOutput()

	return string(out), err
}

// run runs a command and fails the test with its output when it fails.
func run(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()

	out, err := command(dir, env, name, args...)
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, out)
	}

	return out
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, url, user, password string) int {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}

	if password != "" {
		req.SetBasicAuth(user, password)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode
}

func body(t *testing.T, url string) string {
	t.Helper()

	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: HTTP %d", url, resp.StatusCode)
	}

	return string(b)
}
