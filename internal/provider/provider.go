// Package provider is the Terraform provider for Uptime Kuma.
package provider

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

// TypeName prefixes every resource and data source.
const TypeName = "uptimekuma"

// Settings the provider reads when its configuration leaves them out.
const (
	EnvURL        = "UPTIME_KUMA_URL"
	EnvUsername   = "UPTIME_KUMA_USERNAME"
	EnvPassword   = "UPTIME_KUMA_PASSWORD"
	EnvTOTPSecret = "UPTIME_KUMA_TOTP_SECRET"
)

var _ provider.Provider = (*kumaProvider)(nil)

type kumaProvider struct {
	version string
}

// New returns the provider for the given release version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &kumaProvider{version: version}
	}
}

type providerModel struct {
	URL                types.String `tfsdk:"url"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	TOTPSecret         types.String `tfsdk:"totp_secret"`
	Headers            types.Map    `tfsdk:"headers"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
}

func (p *kumaProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = TypeName
	resp.Version = p.version
}

func (p *kumaProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages monitors, notifications, status pages and the rest of an Uptime Kuma 2 instance.",
		MarkdownDescription: "Manages monitors, notifications, status pages and the rest of an " +
			"[Uptime Kuma](https://github.com/louislam/uptime-kuma) 2 instance.\n\n" +
			"Uptime Kuma has no REST API for its configuration, and its API keys only open the Prometheus " +
			"`/metrics` endpoint. The provider logs in with a username and password, as the web interface does.\n\n" +
			"Needs Terraform 1.0 or later.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Address of the instance, e.g. `https://status.example.com`. Defaults to `" + EnvURL + "`.",
			},
			"username": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Login name. Defaults to `" + EnvUsername + "`. Leave out, with `password`, on an instance with authentication disabled.",
			},
			"password": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Password. Defaults to `" + EnvPassword + "`.",
			},
			"totp_secret": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Base32 secret of the user's two-factor authentication, the `secret` in the " +
					"`otpauth://` address shown when it was turned on. Defaults to `" + EnvTOTPSecret + "`.",
			},
			"headers": schema.MapAttribute{
				Optional:            true,
				Sensitive:           true,
				ElementType:         types.StringType,
				MarkdownDescription: "HTTP headers sent with every request, e.g. for an authenticating reverse proxy in front of the instance.",
			},
			"insecure_skip_verify": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Accept any TLS certificate from the instance.",
			},
		},
	}
}

func (p *kumaProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)

	if resp.Diagnostics.HasError() {
		return
	}

	for name, v := range map[string]types.String{
		"url": cfg.URL, "username": cfg.Username, "password": cfg.Password, "totp_secret": cfg.TOTPSecret,
	} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unknown "+name,
				"The provider's "+name+" is only known after apply. Set it to a value known at plan time.")
		}
	}

	if cfg.Headers.IsUnknown() || slices.ContainsFunc(slices.Collect(maps.Values(cfg.Headers.Elements())), attr.Value.IsUnknown) {
		resp.Diagnostics.AddAttributeError(path.Root("headers"), "Unknown headers",
			"The provider's headers are only known after apply. Set them to values known at plan time.")
	}

	if resp.Diagnostics.HasError() {
		return
	}

	kcfg := kuma.Config{
		URL:                stringOr(cfg.URL, os.Getenv(EnvURL)),
		Username:           stringOr(cfg.Username, os.Getenv(EnvUsername)),
		Password:           stringOr(cfg.Password, os.Getenv(EnvPassword)),
		TOTPSecret:         stringOr(cfg.TOTPSecret, os.Getenv(EnvTOTPSecret)),
		InsecureSkipVerify: cfg.InsecureSkipVerify.ValueBool(),
	}

	if !cfg.Headers.IsNull() {
		kcfg.Headers = map[string]string{}
		resp.Diagnostics.Append(cfg.Headers.ElementsAs(ctx, &kcfg.Headers, false)...)
	}

	if kcfg.URL == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Missing url",
			"Set url in the provider configuration or "+EnvURL+" in the environment.")
	}

	if resp.Diagnostics.HasError() {
		return
	}

	client, err := sharedClient(kcfg)
	if err != nil {
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())

		return
	}

	resp.ResourceData = client
	resp.DataSourceData = client
}

func stringOr(v types.String, fallback string) string {
	if v.IsNull() || v.ValueString() == "" {
		return fallback
	}

	return v.ValueString()
}

// Terraform configures the provider again for every command, and tests run
// many commands in one process. The server allows 20 logins a minute, so
// configurations that are the same share one logged in client.
var (
	clientsMu sync.Mutex
	clients   = map[[32]byte]*kuma.Client{}
)

func sharedClient(cfg kuma.Config) (*kuma.Client, error) {
	// %#v prints maps sorted by key, so equal configurations give equal keys.
	key := sha256.Sum256(fmt.Appendf(nil, "%#v", cfg))

	clientsMu.Lock()
	defer clientsMu.Unlock()

	if c, ok := clients[key]; ok {
		return c, nil
	}

	c, err := kuma.New(cfg)
	if err != nil {
		return nil, err
	}

	clients[key] = c

	return c, nil
}

func (p *kumaProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newAPIKeyResource,
		newDockerHostResource,
		newMaintenanceResource,
		newMonitorResource,
		newNotificationResource,
		newProxyResource,
		newRemoteBrowserResource,
		newStatusPageResource,
		newTagResource,
	}
}

func (p *kumaProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newDockerHostDataSource,
		newMonitorDataSource,
		newNotificationDataSource,
		newStatusPageDataSource,
		newTagDataSource,
	}
}
