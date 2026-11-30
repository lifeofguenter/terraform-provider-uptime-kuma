package kuma

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
)

// Monitor is a monitor in the server's own words: its field names, as it
// sends them. The server has close to a hundred fields across all monitor
// types; a Monitor carries all of them, so a change sent back keeps the ones
// the caller did not touch.
type Monitor map[string]json.RawMessage

// ID returns the monitor's id.
func (m Monitor) ID() int64 {
	var id Int
	_ = json.Unmarshal(m["id"], &id)

	return int64(id)
}

// String returns a text field, empty for null or a missing field.
func (m Monitor) String(key string) string {
	var s *string
	_ = json.Unmarshal(m[key], &s)

	if s == nil {
		return ""
	}

	return *s
}

// MonitorTag is a tag on a monitor.
type MonitorTag struct {
	TagID Int    `json:"tag_id"`
	Value string `json:"value"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// Tags returns the monitor's tags.
func (m Monitor) Tags() []MonitorTag {
	var tags []MonitorTag
	_ = json.Unmarshal(m["tags"], &tags)

	return tags
}

// NotificationIDs returns the ids of the notifications the monitor sends to.
func (m Monitor) NotificationIDs() []int64 {
	var byID map[string]bool
	_ = json.Unmarshal(m["notificationIDList"], &byID)

	var ids []int64

	for k, on := range decodeIDKeys(byID) {
		if on {
			ids = append(ids, k)
		}
	}

	return ids
}

func decodeIDKeys(byID map[string]bool) map[int64]bool {
	out := map[int64]bool{}

	for k, v := range byID {
		var id Int
		if json.Unmarshal([]byte(`"`+k+`"`), &id) == nil {
			out[int64(id)] = v
		}
	}

	return out
}

// NotificationIDList is the shape the server takes a monitor's
// notifications in.
func NotificationIDList(ids []int64) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		out[jsonNumber(id)] = true
	}

	return out
}

func jsonNumber(id int64) string {
	b, _ := json.Marshal(id)

	return string(b)
}

// monitorDefaults are the values Uptime Kuma's web interface starts a new
// monitor with. A field it leaves out would be stored as null, which some
// monitor types do not expect.
func monitorDefaults() map[string]any {
	return map[string]any{
		"type":                                "http",
		"name":                                "",
		"parent":                              nil,
		"url":                                 "https://",
		"wsSubprotocol":                       "",
		"method":                              "GET",
		"protocol":                            nil,
		"location":                            "world",
		"ipFamily":                            nil,
		"interval":                            60,
		"retryInterval":                       60,
		"resendInterval":                      0,
		"maxretries":                          0,
		"retryOnlyOnStatusCodeFailure":        false,
		"notificationIDList":                  map[string]bool{},
		"ignoreTls":                           false,
		"upsideDown":                          false,
		"expiryNotification":                  false,
		"domainExpiryNotification":            true,
		"maxredirects":                        10,
		"accepted_statuscodes":                []string{"200-299"},
		"saveResponse":                        false,
		"saveErrorResponse":                   true,
		"responseMaxLength":                   1024,
		"dns_resolve_type":                    "A",
		"dns_resolve_server":                  "",
		"docker_container":                    "",
		"docker_host":                         nil,
		"proxyId":                             nil,
		"basic_auth_user":                     "",
		"basic_auth_pass":                     "",
		"bearer_token":                        "",
		"mqttUsername":                        "",
		"mqttPassword":                        "",
		"mqttTopic":                           "",
		"mqttWebsocketPath":                   "",
		"mqttSuccessMessage":                  "",
		"mqttCheckType":                       "keyword",
		"authMethod":                          nil,
		"oauth_auth_method":                   "client_secret_basic",
		"httpBodyEncoding":                    "json",
		"kafkaProducerBrokers":                []string{},
		"kafkaProducerSaslOptions":            map[string]any{"mechanism": "None"},
		"cacheBust":                           false,
		"kafkaProducerSsl":                    false,
		"kafkaProducerAllowAutoTopicCreation": false,
		"gamedigGivenPortOnly":                true,
		"gamedigToken":                        "",
		"remote_browser":                      nil,
		"screenshot_delay":                    0,
		"rabbitmqNodes":                       []string{},
		"rabbitmqUsername":                    "",
		"rabbitmqPassword":                    "",
		"conditions":                          []any{},
		"system_service_name":                 "",
		"sshAuthMethod":                       "password",
		"ntpStratumThreshold":                 5,
		"ntpTimeOffsetThreshold":              1000,
		"ntpRootDispersionThreshold":          500,
	}
}

// GetMonitor returns a monitor, or ErrNotFound.
func (c *Client) GetMonitor(ctx context.Context, id int64) (Monitor, error) {
	var res struct {
		Monitor Monitor `json:"monitor"`
	}

	if err := c.do(ctx, &res, "getMonitor", id); err != nil {
		// The server answers a monitor that is not there with a failed
		// property lookup; the list it keeps current says what that meant.
		if _, ok := c.state.monitor(id); !ok && isRefusal(err) {
			return nil, ErrNotFound
		}

		return nil, err
	}

	return res.Monitor, nil
}

// Monitors returns every monitor of the user.
func (c *Client) Monitors(ctx context.Context) ([]Monitor, error) {
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}

	return decodeAll[Monitor](c.state.allMonitors())
}

// AddMonitor creates a monitor from the web interface's defaults overlaid
// with fields, and returns its id.
func (c *Client) AddMonitor(ctx context.Context, fields map[string]any) (int64, error) {
	m := monitorDefaults()
	maps.Copy(m, fields)
	delete(m, "id")

	var res struct {
		MonitorID Int `json:"monitorID"`
	}

	if err := c.do(ctx, &res, "add", m); err != nil {
		return 0, err
	}

	return int64(res.MonitorID), nil
}

// EditMonitor changes the given fields of a monitor and keeps the others.
func (c *Client) EditMonitor(ctx context.Context, id int64, fields map[string]any) error {
	cur, err := c.GetMonitor(ctx, id)
	if err != nil {
		return err
	}

	m := make(map[string]any, len(cur)+len(fields))
	for k, v := range cur {
		m[k] = v
	}

	maps.Copy(m, fields)
	m["id"] = id

	return c.do(ctx, nil, "editMonitor", m)
}

// DeleteMonitor deletes a monitor. The children of a group are kept and lose
// their parent. A monitor that is not there is not an error.
func (c *Client) DeleteMonitor(ctx context.Context, id int64) error {
	if err := c.do(ctx, nil, "deleteMonitor", id, false); err != nil {
		return err
	}

	c.state.removeMonitor(id)

	return nil
}

// PauseMonitor stops a monitor from checking.
func (c *Client) PauseMonitor(ctx context.Context, id int64) error {
	return c.do(ctx, nil, "pauseMonitor", id)
}

// ResumeMonitor starts a paused monitor again.
func (c *Client) ResumeMonitor(ctx context.Context, id int64) error {
	return c.do(ctx, nil, "resumeMonitor", id)
}

// AddMonitorTag puts a tag on a monitor.
func (c *Client) AddMonitorTag(ctx context.Context, tagID, monitorID int64, value string) error {
	return c.do(ctx, nil, "addMonitorTag", tagID, monitorID, value)
}

// DeleteMonitorTag takes a tag with the given value off a monitor.
func (c *Client) DeleteMonitorTag(ctx context.Context, tagID, monitorID int64, value string) error {
	return c.do(ctx, nil, "deleteMonitorTag", tagID, monitorID, value)
}

func isRefusal(err error) bool {
	var kerr *Error

	return errors.As(err, &kerr)
}
