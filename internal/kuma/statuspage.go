package kuma

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// StatusPageThemes are the colour schemes a status page can use.
var StatusPageThemes = []string{"auto", "light", "dark"}

// StatusPageAnalyticsTypes are the analytics services a status page can load.
var StatusPageAnalyticsTypes = []string{"google", "umami", "plausible", "matomo", "rybbit"}

// StatusPage is a public page showing the state of a set of monitors.
type StatusPage struct {
	ID                    Int      `json:"id"`
	Slug                  string   `json:"slug"`
	Title                 string   `json:"title"`
	Description           *string  `json:"description"`
	Icon                  string   `json:"icon"`
	Theme                 string   `json:"theme"`
	AutoRefreshInterval   Int      `json:"autoRefreshInterval"`
	ShowTags              Bool     `json:"showTags"`
	DomainNameList        []string `json:"domainNameList"`
	CustomCSS             *string  `json:"customCSS"`
	FooterText            *string  `json:"footerText"`
	ShowPoweredBy         Bool     `json:"showPoweredBy"`
	AnalyticsID           *string  `json:"analyticsId"`
	AnalyticsScriptURL    *string  `json:"analyticsScriptUrl"`
	AnalyticsType         *string  `json:"analyticsType"`
	ShowCertificateExpiry Bool     `json:"showCertificateExpiry"`
	ShowOnlyLastHeartbeat Bool     `json:"showOnlyLastHeartbeat"`
	RSSTitle              *string  `json:"rssTitle"`
}

// StatusPageGroup is a titled section of monitors on a status page.
type StatusPageGroup struct {
	Name     string              `json:"name"`
	Monitors []StatusPageMonitor `json:"monitorList"`
}

// StatusPageMonitor is a monitor on a status page. SendURL links its name
// to URL, or to the monitored address when URL is nil.
type StatusPageMonitor struct {
	ID      Int     `json:"id"`
	SendURL Bool    `json:"sendUrl"`
	URL     *string `json:"url,omitempty"`

	// Only read: the monitor's own address. The page's data gives that one
	// as URL too when the monitor has no other.
	OwnURL string `json:"-"`
}

// GetStatusPage returns a status page with its groups, or ErrNotFound.
func (c *Client) GetStatusPage(ctx context.Context, slug string) (StatusPage, []StatusPageGroup, error) {
	var res struct {
		Config StatusPage `json:"config"`
	}

	if err := c.do(ctx, &res, "getStatusPage", slug); err != nil {
		return StatusPage{}, nil, notFoundIf(err, "No slug?")
	}

	groups, err := c.statusPageGroups(ctx, res.Config.Slug)
	if err != nil {
		return StatusPage{}, nil, err
	}

	for i := range groups {
		for j := range groups[i].Monitors {
			mon := &groups[i].Monitors[j]
			if raw, ok := c.state.monitor(int64(mon.ID)); ok {
				var m Monitor
				if json.Unmarshal(raw, &m) == nil {
					mon.OwnURL = m.String("url")
				}
			}
		}
	}

	return res.Config, groups, nil
}

// The groups are only on the page's public data, served over HTTP.
func (c *Client) statusPageGroups(ctx context.Context, slug string) ([]StatusPageGroup, error) {
	u, err := url.Parse(c.cfg.URL)
	if err != nil {
		return nil, err
	}

	u.Path = strings.TrimSuffix(u.Path, "/") + "/api/status-page/" + url.PathEscape(slug)
	u.RawQuery = ""

	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}

	for k, v := range c.header {
		req.Header[k] = v
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("status page %s: %w", slug, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, readLimit))
	if err != nil {
		return nil, fmt.Errorf("status page %s: %w", slug, err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status page %s: HTTP %d", slug, resp.StatusCode)
	}

	var data struct {
		PublicGroupList []StatusPageGroup `json:"publicGroupList"`
	}

	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("status page %s: decode: %w", slug, err)
	}

	return data.PublicGroupList, nil
}

// AddStatusPage creates an empty status page.
func (c *Client) AddStatusPage(ctx context.Context, title, slug string) error {
	return c.do(ctx, nil, "addStatusPage", title, slug)
}

// SaveStatusPage replaces the settings and groups of the status page at
// slug. The page's slug changes to p.Slug.
func (c *Client) SaveStatusPage(ctx context.Context, slug string, p StatusPage, groups []StatusPageGroup) error {
	if p.DomainNameList == nil {
		p.DomainNameList = []string{}
	}

	if groups == nil {
		groups = []StatusPageGroup{}
	}

	for i := range groups {
		if groups[i].Monitors == nil {
			groups[i].Monitors = []StatusPageMonitor{}
		}
	}

	icon := p.Icon
	if icon == "" {
		icon = "/icon.svg"
	}

	return notFoundIf(c.do(ctx, nil, "saveStatusPage", slug, p, icon, groups), "No slug?")
}

// DeleteStatusPage deletes a status page.
func (c *Client) DeleteStatusPage(ctx context.Context, slug string) error {
	return notFoundIf(c.do(ctx, nil, "deleteStatusPage", slug), "Status Page is not found")
}
