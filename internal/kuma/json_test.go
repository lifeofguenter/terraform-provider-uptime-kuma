package kuma

import (
	"encoding/json"
	"testing"
	"time"
)

func TestBool(t *testing.T) {
	for in, want := range map[string]bool{
		"true": true, "1": true, `"1"`: true, `"true"`: true,
		"false": false, "0": false, `"0"`: false, `"false"`: false, "null": false, `""`: false,
	} {
		var b Bool
		if err := json.Unmarshal([]byte(in), &b); err != nil || bool(b) != want {
			t.Errorf("Bool(%s) = %v, %v; want %v", in, b, err, want)
		}
	}

	var b Bool
	if err := json.Unmarshal([]byte(`2`), &b); err == nil {
		t.Error("Bool(2) succeeded")
	}
}

func TestInt(t *testing.T) {
	for in, want := range map[string]int64{"7": 7, `"12"`: 12, "null": 0, `""`: 0, "3.0": 3} {
		var n Int
		if err := json.Unmarshal([]byte(in), &n); err != nil || int64(n) != want {
			t.Errorf("Int(%s) = %v, %v; want %d", in, n, err, want)
		}
	}

	var n Int
	if err := json.Unmarshal([]byte(`"x"`), &n); err == nil {
		t.Error(`Int("x") succeeded`)
	}
}

func TestDayOfMonth(t *testing.T) {
	out, err := json.Marshal([]DayOfMonth{"1", "31", "lastDay1"})
	if err != nil || string(out) != `[1,31,"lastDay1"]` {
		t.Fatalf("Marshal = %s, %v", out, err)
	}

	var days []DayOfMonth
	if err := json.Unmarshal([]byte(`[2,"lastDay2","15"]`), &days); err != nil {
		t.Fatal(err)
	}

	if len(days) != 3 || days[0] != "2" || days[1] != "lastDay2" || days[2] != "15" {
		t.Fatalf("Unmarshal = %v", days)
	}

	for _, bad := range []string{`[true]`, `["x`} {
		if err := json.Unmarshal([]byte(bad), &days); err == nil {
			t.Errorf("Unmarshal(%s) succeeded", bad)
		}
	}
}

func TestFindByID(t *testing.T) {
	list := []json.RawMessage{
		json.RawMessage(`{"id":1,"name":"a"}`),
		json.RawMessage(`not json`),
		json.RawMessage(`{"id":"2","name":"b"}`),
		json.RawMessage(`{"id":3,"name":7}`),
	}

	got, err := findByID[Tag](list, 2)
	if err != nil || got.Name != "b" {
		t.Fatalf("findByID(2) = %+v, %v", got, err)
	}

	if _, err := findByID[Tag](list, 9); err != ErrNotFound {
		t.Fatalf("findByID(9) err = %v", err)
	}

	if _, err := findByID[Tag](list, 3); err == nil {
		t.Fatal("findByID(3) decoded a number as a name")
	}

	if _, err := decodeAll[Tag](list); err == nil {
		t.Fatal("decodeAll decoded invalid JSON")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 appendix B, SHA-1, cut to six digits.
	key, err := decodeTOTPSecret("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	if err != nil {
		t.Fatal(err)
	}

	for unix, want := range map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1234567890:  "005924",
		20000000000: "353130",
	} {
		if got := totp(key, time.Unix(unix, 0)); got != want {
			t.Errorf("totp(%d) = %s; want %s", unix, got, want)
		}
	}

	if _, err := decodeTOTPSecret("!"); err == nil {
		t.Error("invalid secret decoded")
	}

	if _, err := decodeTOTPSecret("gezdgnbvgy3tqojq===="); err != nil {
		t.Errorf("lower case padded secret: %v", err)
	}
}

func TestParseLocalTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}

	want := time.Date(2099, 3, 1, 23, 0, 0, 0, berlin)

	for _, in := range []string{"2099-03-01 23:00:00", "2099-03-01T23:00:00", "2099-03-01 23:00", "2099-03-01T23:00", "2099-03-01T22:00:00.000Z"} {
		got, err := ParseLocalTime(in, berlin)
		if err != nil || !got.Equal(want) {
			t.Errorf("ParseLocalTime(%q) = %v, %v; want %v", in, got, err, want)
		}
	}

	if _, err := ParseLocalTime("yesterday", berlin); err == nil {
		t.Error("ParseLocalTime(yesterday) succeeded")
	}

	if got := FormatLocalTime(want.UTC(), berlin); got != "2099-03-01 23:00:00" {
		t.Errorf("FormatLocalTime = %q", got)
	}
}

func TestMonitorAccessors(t *testing.T) {
	var m Monitor
	if err := json.Unmarshal([]byte(`{
		"id": 5, "name": "web", "description": null,
		"notificationIDList": {"1": true, "2": false, "x": true},
		"tags": [{"tag_id": 3, "value": "prod", "name": "env", "color": "#000"}]
	}`), &m); err != nil {
		t.Fatal(err)
	}

	if m.ID() != 5 || m.String("name") != "web" || m.String("description") != "" || m.String("missing") != "" {
		t.Fatalf("accessors: %d %q", m.ID(), m.String("name"))
	}

	if ids := m.NotificationIDs(); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("NotificationIDs = %v", ids)
	}

	if tags := m.Tags(); len(tags) != 1 || tags[0].TagID != 3 || tags[0].Value != "prod" {
		t.Fatalf("Tags = %+v", tags)
	}

	if got := NotificationIDList([]int64{4}); !got["4"] || len(got) != 1 {
		t.Fatalf("NotificationIDList = %v", got)
	}
}

func TestStateIgnoresMalformedEvents(t *testing.T) {
	s := newState()
	s.apply("monitorList", []json.RawMessage{json.RawMessage(`{"1":{"id":1},"x":{}}`)})
	s.apply("monitorList", []json.RawMessage{json.RawMessage(`[]`)})
	s.apply("updateMonitorIntoList", []json.RawMessage{json.RawMessage(`{"2":{"id":2}}`)})
	s.apply("deleteMonitorFromList", []json.RawMessage{json.RawMessage(`"x"`)})
	s.apply("info", []json.RawMessage{json.RawMessage(`[]`)})
	s.apply("proxyList", []json.RawMessage{json.RawMessage(`{}`)})
	s.apply("proxyList", nil)

	if _, ok := s.monitor(2); !ok {
		t.Fatal("update after a malformed list lost")
	}

	if len(s.allMonitors()) != 1 {
		t.Fatalf("monitors = %d, want 1", len(s.allMonitors()))
	}
}
