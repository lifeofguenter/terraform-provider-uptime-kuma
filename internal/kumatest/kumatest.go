// Package kumatest connects tests to the Uptime Kuma they run against.
//
// The instance comes from docker-compose.test.yml on a developer's machine
// (make test-up) and from the test job's service in CI. Tests never start it
// themselves.
package kumatest

import (
	"context"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

// The defaults match docker-compose.test.yml.
const (
	defaultURL      = "http://127.0.0.1:3911"
	defaultUsername = "admin"
	defaultPassword = "Kuma-test-Passw0rd"
)

// Settings that point the tests at another instance.
const (
	EnvURL      = "UPTIME_KUMA_TEST_URL"
	EnvUsername = "UPTIME_KUMA_TEST_USERNAME"
	EnvPassword = "UPTIME_KUMA_TEST_PASSWORD"
	// EnvStrict makes a missing instance fail the test instead of skipping
	// it, so a coverage run cannot pass over tests that never ran. CI sets
	// it, and so does make cover.
	EnvStrict = "UPTIME_KUMA_TEST_STRICT"
)

// Config returns the address and login of the test instance.
func Config() kuma.Config {
	return kuma.Config{
		URL:      env(EnvURL, defaultURL),
		Username: env(EnvUsername, defaultUsername),
		Password: env(EnvPassword, defaultPassword),
		Timeout:  30 * time.Second,
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return fallback
}

var (
	setupOnce sync.Once
	errSetup  error

	sharedMu sync.Mutex
	shared   *kuma.Client
)

// Require skips the test when the instance is not reachable, or fails it in
// strict mode, and creates the test user on a fresh instance.
func Require(t testing.TB) kuma.Config {
	t.Helper()

	cfg := Config()

	if err := reachable(cfg.URL); err != nil {
		if os.Getenv(EnvStrict) != "" {
			t.Fatalf("Uptime Kuma at %s: %v", cfg.URL, err)
		}

		t.Skipf("Uptime Kuma at %s is not running (make test-up): %v", cfg.URL, err)
	}

	setupOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		errSetup = kuma.Setup(ctx, cfg)
	})

	if errSetup != nil {
		t.Fatalf("set up Uptime Kuma at %s: %v", cfg.URL, errSetup)
	}

	return cfg
}

// Client returns a client logged in to the test instance, shared by every
// test in the package: the server allows 20 logins a minute.
func Client(t testing.TB) *kuma.Client {
	t.Helper()

	cfg := Require(t)

	sharedMu.Lock()
	defer sharedMu.Unlock()

	if shared == nil {
		c, err := kuma.New(cfg)
		if err != nil {
			t.Fatal(err)
		}

		shared = c
	}

	if err := shared.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	return shared
}

func reachable(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}

	host := u.Host
	if u.Port() == "" {
		port := "80"
		if u.Scheme == "https" {
			port = "443"
		}

		host = net.JoinHostPort(u.Hostname(), port)
	}

	conn, err := net.DialTimeout("tcp", host, 2*time.Second)
	if err != nil {
		return err
	}

	return conn.Close()
}
