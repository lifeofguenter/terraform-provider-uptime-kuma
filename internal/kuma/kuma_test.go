package kuma_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kumatest"
)

// These run against a real Uptime Kuma: see internal/kumatest.

const missing = 999999

func TestServerInfo(t *testing.T) {
	c := kumatest.Client(t)
	ctx := context.Background()

	info, err := c.Info(ctx)
	if err != nil || info.Version == "" {
		t.Fatalf("Info = %+v, %v", info, err)
	}

	if _, err := c.ServerLocation(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestMissingObjects(t *testing.T) {
	c := kumatest.Client(t)
	ctx := context.Background()

	checks := map[string]error{}
	_, checks["GetMonitor"] = c.GetMonitor(ctx, missing)
	checks["EditMonitor"] = c.EditMonitor(ctx, missing, map[string]any{"name": "x"})
	_, checks["GetTag"] = c.GetTag(ctx, missing)
	checks["EditTag"] = c.EditTag(ctx, kuma.Tag{ID: missing, Name: "x", Color: "#000"})
	_, checks["GetNotification"] = c.GetNotification(ctx, missing)
	_, checks["SaveNotification"] = c.SaveNotification(ctx, kuma.Notification{ID: missing, Name: "x", Type: "webhook"}, false)
	checks["DeleteNotification"] = c.DeleteNotification(ctx, missing)
	_, checks["GetProxy"] = c.GetProxy(ctx, missing)
	_, checks["SaveProxy"] = c.SaveProxy(ctx, kuma.Proxy{ID: missing, Protocol: "http", Host: "x", Port: 1}, false)
	checks["DeleteProxy"] = c.DeleteProxy(ctx, missing)
	_, checks["GetDockerHost"] = c.GetDockerHost(ctx, missing)
	_, checks["SaveDockerHost"] = c.SaveDockerHost(ctx, kuma.DockerHost{ID: missing, Name: "x", DockerType: "socket", DockerDaemon: "/x"})
	checks["DeleteDockerHost"] = c.DeleteDockerHost(ctx, missing)
	_, checks["GetRemoteBrowser"] = c.GetRemoteBrowser(ctx, missing)
	_, checks["SaveRemoteBrowser"] = c.SaveRemoteBrowser(ctx, kuma.RemoteBrowser{ID: missing, Name: "x", URL: "ws://x"})
	checks["DeleteRemoteBrowser"] = c.DeleteRemoteBrowser(ctx, missing)
	_, checks["GetAPIKey"] = c.GetAPIKey(ctx, missing)
	_, _, _, checks["GetMaintenance"] = c.GetMaintenance(ctx, missing)
	checks["EditMaintenance"] = c.EditMaintenance(ctx, kuma.Maintenance{ID: missing, Strategy: "manual", DateRange: []*string{nil}})
	_, _, checks["GetStatusPage"] = c.GetStatusPage(ctx, "missing-page")
	checks["SaveStatusPage"] = c.SaveStatusPage(ctx, "missing-page", kuma.StatusPage{Slug: "missing-page", Title: "x"}, nil)
	checks["DeleteStatusPage"] = c.DeleteStatusPage(ctx, "missing-page")

	// Deleting a monitor that is not there is not an error to the server.
	if err := c.DeleteMonitor(ctx, missing); err != nil {
		t.Errorf("DeleteMonitor: %v", err)
	}

	for name, err := range checks {
		if !errors.Is(err, kuma.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
}

func TestMonitorLifecycle(t *testing.T) {
	c := kumatest.Client(t)
	ctx := context.Background()

	id, err := c.AddMonitor(ctx, map[string]any{"name": "lifecycle", "type": "push", "pushToken": "lifecycle-token", "active": false})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.DeleteMonitor(context.Background(), id) })

	if err := c.ResumeMonitor(ctx, id); err != nil {
		t.Fatal(err)
	}

	if err := c.EditMonitor(ctx, id, map[string]any{"name": "lifecycle-2"}); err != nil {
		t.Fatal(err)
	}

	monitors, err := c.Monitors(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var found kuma.Monitor
	for _, m := range monitors {
		if m.ID() == id {
			found = m
		}
	}

	if found.String("name") != "lifecycle-2" || string(found["active"]) != "true" {
		t.Fatalf("monitor in the list: name %q active %s", found.String("name"), found["active"])
	}

	// Kept from before the edit: the fields not sent are not lost.
	m, err := c.GetMonitor(ctx, id)
	if err != nil || m.String("pushToken") != "lifecycle-token" {
		t.Fatalf("GetMonitor = %q, %v", m.String("pushToken"), err)
	}

	if _, err := c.AddMonitor(ctx, map[string]any{"name": "bad", "interval": 0}); err == nil {
		t.Fatal("monitor with interval 0 created")
	}
}

func TestLists(t *testing.T) {
	c := kumatest.Client(t)
	ctx := context.Background()

	id, err := c.SaveProxy(ctx, kuma.Proxy{Protocol: "https", Host: "lists.example.com", Port: 8443, Auth: true, Username: "u", Password: "p"}, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.DeleteProxy(context.Background(), id) })

	proxies, err := c.Proxies(ctx)
	if err != nil || !containsID(proxies, id, func(p kuma.Proxy) int64 { return int64(p.ID) }) {
		t.Fatalf("Proxies = %v, %v", proxies, err)
	}

	bid, err := c.SaveRemoteBrowser(ctx, kuma.RemoteBrowser{Name: "lists", URL: "ws://lists.example.com"})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.DeleteRemoteBrowser(context.Background(), bid) })

	browsers, err := c.RemoteBrowsers(ctx)
	if err != nil || !containsID(browsers, bid, func(b kuma.RemoteBrowser) int64 { return int64(b.ID) }) {
		t.Fatalf("RemoteBrowsers = %v, %v", browsers, err)
	}

	expires := time.Now().Add(time.Hour)

	kid, key, err := c.AddAPIKey(ctx, "lists", &expires, true)
	if err != nil || key == "" {
		t.Fatalf("AddAPIKey = %q, %v", key, err)
	}

	keys, err := c.APIKeys(ctx)
	if err != nil || !containsID(keys, kid, func(k kuma.APIKey) int64 { return int64(k.ID) }) {
		t.Fatalf("APIKeys = %v, %v", keys, err)
	}

	if err := c.DeleteAPIKey(ctx, kid); err != nil {
		t.Fatal(err)
	}

	if _, err := c.GetAPIKey(ctx, kid); !errors.Is(err, kuma.ErrNotFound) {
		t.Fatalf("deleted key: %v", err)
	}
}

func TestReconnect(t *testing.T) {
	c := kumatest.Client(t)
	ctx := context.Background()

	c.Close()

	if _, err := c.Tags(ctx); err != nil {
		t.Fatalf("after Close: %v", err)
	}
}

func TestWrongPassword(t *testing.T) {
	cfg := kumatest.Require(t)
	cfg.Password = "wrong-password"

	c, err := kuma.New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	err = c.Connect(context.Background())

	var kerr *kuma.Error
	if !errors.As(err, &kerr) || kerr.Event != "login" {
		t.Fatalf("err = %v, want a refused login", err)
	}
}

func TestSetupOnAnInstanceWithAUser(t *testing.T) {
	cfg := kumatest.Require(t)

	if err := kuma.Setup(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}

	cfg.URL = "kuma"
	if err := kuma.Setup(context.Background(), cfg); err == nil {
		t.Fatal("Setup with an invalid URL succeeded")
	}
}

func containsID[T any](list []T, id int64, idOf func(T) int64) bool {
	for _, x := range list {
		if idOf(x) == id {
			return true
		}
	}

	return false
}
