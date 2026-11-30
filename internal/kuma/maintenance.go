package kuma

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"time"
)

// MaintenanceStrategies are the ways a maintenance window can be scheduled.
var MaintenanceStrategies = []string{
	"manual",
	"single",
	"recurring-interval",
	"recurring-weekday",
	"recurring-day-of-month",
	"cron",
}

// SameAsServer is the time zone option that follows the server's zone.
const SameAsServer = "SAME_AS_SERVER"

// TimeOfDay is a wall clock time in the maintenance's time zone.
type TimeOfDay struct {
	Hours   Int `json:"hours"`
	Minutes Int `json:"minutes"`
}

// DayOfMonth is a day number, or lastDay1 to lastDay4 counting from the end
// of the month.
type DayOfMonth string

// MarshalJSON sends day numbers as numbers, the way the web interface does.
func (d DayOfMonth) MarshalJSON() ([]byte, error) {
	if n, err := strconv.Atoi(string(d)); err == nil {
		return json.Marshal(n)
	}

	return json.Marshal(string(d))
}

// UnmarshalJSON implements json.Unmarshaler.
func (d *DayOfMonth) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}

		*d = DayOfMonth(s)

		return nil
	}

	var n Int
	if err := n.UnmarshalJSON(data); err != nil {
		return err
	}

	*d = DayOfMonth(strconv.FormatInt(int64(n), 10))

	return nil
}

// Maintenance is a window in which monitors report maintenance instead of
// down. The dates in DateRange are wall clock times in the maintenance's
// time zone.
type Maintenance struct {
	ID              Int          `json:"id,omitempty"`
	Title           string       `json:"title"`
	Description     string       `json:"description"`
	Strategy        string       `json:"strategy"`
	Active          Bool         `json:"active"`
	IntervalDay     Int          `json:"intervalDay"`
	DateRange       []*string    `json:"dateRange"`
	TimeRange       []TimeOfDay  `json:"timeRange"`
	Weekdays        []Int        `json:"weekdays"`
	DaysOfMonth     []DayOfMonth `json:"daysOfMonth"`
	Cron            string       `json:"cron"`
	DurationMinutes Int          `json:"durationMinutes"`
	TimezoneOption  string       `json:"timezoneOption"`

	// Only read: the zone the option resolves to, and the current status.
	Timezone string `json:"timezone,omitempty"`
	Status   string `json:"status,omitempty"`
}

// Location returns the time zone the maintenance's dates are in.
func (c *Client) Location(ctx context.Context, timezoneOption string) (*time.Location, error) {
	if timezoneOption == "" || timezoneOption == SameAsServer {
		return c.ServerLocation(ctx)
	}

	return time.LoadLocation(timezoneOption)
}

// FormatLocalTime writes a time the way the server reads a date without a
// zone.
func FormatLocalTime(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(sqlDateTime)
}

// ParseLocalTime reads a date the server sent without a zone, in loc.
func ParseLocalTime(s string, loc *time.Location) (time.Time, error) {
	return parseLocalTime(s, loc)
}

// GetMaintenance returns a maintenance with the ids of its monitors and
// status pages, or ErrNotFound.
func (c *Client) GetMaintenance(ctx context.Context, id int64) (Maintenance, []int64, []int64, error) {
	var res struct {
		Maintenance Maintenance `json:"maintenance"`
	}

	if err := c.do(ctx, &res, "getMaintenance", id); err != nil {
		if !c.state.maintenance(id) && isRefusal(err) {
			return Maintenance{}, nil, nil, ErrNotFound
		}

		return Maintenance{}, nil, nil, err
	}

	var monitors struct {
		Monitors []struct {
			ID Int `json:"id"`
		} `json:"monitors"`
	}

	if err := c.do(ctx, &monitors, "getMonitorMaintenance", id); err != nil {
		return Maintenance{}, nil, nil, err
	}

	var pages struct {
		StatusPages []struct {
			ID Int `json:"id"`
		} `json:"statusPages"`
	}

	if err := c.do(ctx, &pages, "getMaintenanceStatusPage", id); err != nil {
		return Maintenance{}, nil, nil, err
	}

	monitorIDs := make([]int64, 0, len(monitors.Monitors))
	for _, m := range monitors.Monitors {
		monitorIDs = append(monitorIDs, int64(m.ID))
	}

	pageIDs := make([]int64, 0, len(pages.StatusPages))
	for _, p := range pages.StatusPages {
		pageIDs = append(pageIDs, int64(p.ID))
	}

	return res.Maintenance, monitorIDs, pageIDs, nil
}

// AddMaintenance creates a maintenance and returns its id.
func (c *Client) AddMaintenance(ctx context.Context, m Maintenance) (int64, error) {
	m.ID = 0

	var res struct {
		MaintenanceID Int `json:"maintenanceID"`
	}

	if err := c.do(ctx, &res, "addMaintenance", m); err != nil {
		return 0, err
	}

	return int64(res.MaintenanceID), nil
}

// EditMaintenance replaces a maintenance.
func (c *Client) EditMaintenance(ctx context.Context, m Maintenance) error {
	if err := c.do(ctx, nil, "editMaintenance", m); err != nil {
		if !c.state.maintenance(int64(m.ID)) && isRefusal(err) {
			return ErrNotFound
		}

		return err
	}

	return nil
}

// SetMaintenanceActive pauses or resumes a maintenance.
func (c *Client) SetMaintenanceActive(ctx context.Context, id int64, active bool) error {
	event := "pauseMaintenance"
	if active {
		event = "resumeMaintenance"
	}

	return c.do(ctx, nil, event, id)
}

// SetMaintenanceMonitors replaces the monitors a maintenance covers.
func (c *Client) SetMaintenanceMonitors(ctx context.Context, id int64, monitorIDs []int64) error {
	return c.do(ctx, nil, "addMonitorMaintenance", id, idObjects(monitorIDs))
}

// SetMaintenanceStatusPages replaces the status pages a maintenance shows on.
func (c *Client) SetMaintenanceStatusPages(ctx context.Context, id int64, pageIDs []int64) error {
	return c.do(ctx, nil, "addMaintenanceStatusPage", id, idObjects(pageIDs))
}

// DeleteMaintenance deletes a maintenance.
func (c *Client) DeleteMaintenance(ctx context.Context, id int64) error {
	if err := c.do(ctx, nil, "deleteMaintenance", id); err != nil {
		return err
	}

	c.state.removeMaintenance(id)

	return nil
}

func idObjects(ids []int64) []map[string]int64 {
	out := make([]map[string]int64, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]int64{"id": id})
	}

	return out
}
