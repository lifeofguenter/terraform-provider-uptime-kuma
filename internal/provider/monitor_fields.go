package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

// A monitor has close to a hundred settings, most of them for one or two
// monitor types. Each is a row here: its attribute, the server's name for
// it, and how the two convert. The schema, the request and the state are
// all built from this table.

type fieldKind int

const (
	// Text with no default: null in Terraform is null or the empty string
	// on the server.
	kindString fieldKind = iota
	// Text with a default.
	kindStringDefault
	// Whole number with a default.
	kindInt
	// Whole number that may be null, such as the id of another object.
	kindNullInt
	// Number with a default.
	kindFloat
	kindBool
	// List of text with a default.
	kindStringList
	// JSON the server keeps as text.
	kindJSONText
	// JSON the server keeps as a value, with a default.
	kindJSONValue
)

type monitorField struct {
	attr      string
	key       string
	kind      fieldKind
	def       any
	min       int64
	sensitive bool
	desc      string
}

// What a null text attribute is sent as: the web interface's starting
// value for the field, "" or null.
func (f monitorField) empty() any {
	if f.key == "url" {
		return ""
	}

	if v, ok := kumaMonitorDefaults[f.key].(string); ok && v == "" {
		return ""
	}

	return nil
}

var kumaMonitorDefaults = map[string]any{
	"wsSubprotocol":       "",
	"docker_container":    "",
	"basic_auth_user":     "",
	"basic_auth_pass":     "",
	"bearer_token":        "",
	"mqttUsername":        "",
	"mqttPassword":        "",
	"mqttTopic":           "",
	"mqttWebsocketPath":   "",
	"mqttSuccessMessage":  "",
	"gamedigToken":        "",
	"rabbitmqUsername":    "",
	"rabbitmqPassword":    "",
	"system_service_name": "",
}

var monitorFields = []monitorField{
	// Every type.
	{attr: "description", key: "description", kind: kindString, desc: "Description shown with the monitor."},
	{attr: "parent_id", key: "parent", kind: kindNullInt, desc: "ID of the `group` monitor this monitor belongs to."},
	{attr: "interval", key: "interval", kind: kindInt, def: 60, min: 1, desc: "Seconds between checks."},
	{attr: "retry_interval", key: "retryInterval", kind: kindInt, def: 60, min: 1, desc: "Seconds between checks while retrying a failed check."},
	{attr: "resend_interval", key: "resendInterval", kind: kindInt, def: 0, desc: "Send the down notification again after this many failed checks in a row. `0` sends it once."},
	{attr: "max_retries", key: "maxretries", kind: kindInt, def: 0, desc: "Failed checks in a row before the monitor is down."},
	{attr: "timeout", key: "timeout", kind: kindFloat, def: 48.0, desc: "Seconds a check may take."},
	{attr: "upside_down", key: "upsideDown", kind: kindBool, def: false, desc: "Report up when the check fails and down when it succeeds."},
	{attr: "accepted_status_codes", key: "accepted_statuscodes", kind: kindStringList, def: []string{"200-299"}, desc: "HTTP status codes that count as up, single codes or ranges such as `200-299`."},
	{attr: "conditions", key: "conditions", kind: kindJSONValue, def: "[]", desc: "Conditions on the result, as JSON (DNS and other types that support them)."},

	// HTTP, keyword and JSON query.
	{attr: "url", key: "url", kind: kindString, desc: "Address to check (`http`, `keyword`, `json-query`, `real-browser`, `websocket-upgrade`)."},
	{attr: "method", key: "method", kind: kindStringDefault, def: "GET", desc: "HTTP method."},
	{attr: "body", key: "body", kind: kindString, desc: "Request body."},
	{attr: "headers", key: "headers", kind: kindJSONText, desc: "Request headers as a JSON object."},
	{attr: "http_body_encoding", key: "httpBodyEncoding", kind: kindStringDefault, def: "json", desc: "Encoding of `body`: `json`, `form` or `xml`."},
	{attr: "max_redirects", key: "maxredirects", kind: kindInt, def: 10, desc: "Redirects to follow. `0` follows none."},
	{attr: "ignore_tls", key: "ignoreTls", kind: kindBool, def: false, desc: "Accept any TLS certificate."},
	{attr: "expiry_notification", key: "expiryNotification", kind: kindBool, def: false, desc: "Notify before the TLS certificate expires."},
	{attr: "domain_expiry_notification", key: "domainExpiryNotification", kind: kindBool, def: true, desc: "Notify before the domain expires."},
	{attr: "cache_bust", key: "cacheBust", kind: kindBool, def: false, desc: "Add a random query parameter to every request."},
	{attr: "ip_family", key: "ipFamily", kind: kindString, desc: "Address family to connect with: `ipv4` or `ipv6`. Unset picks either."},
	{attr: "proxy_id", key: "proxyId", kind: kindNullInt, desc: "ID of the proxy to send requests through."},
	{attr: "save_response", key: "saveResponse", kind: kindBool, def: false, desc: "Keep the response body of every check."},
	{attr: "save_error_response", key: "saveErrorResponse", kind: kindBool, def: true, desc: "Keep the response body of failed checks."},
	{attr: "response_max_length", key: "responseMaxLength", kind: kindInt, def: 1024, desc: "Bytes of a response body to keep."},
	{attr: "retry_only_on_status_code_failure", key: "retryOnlyOnStatusCodeFailure", kind: kindBool, def: false, desc: "Retry only when the status code is not accepted, not on timeouts or connection errors."},
	{attr: "auth_method", key: "authMethod", kind: kindString, desc: "Authentication: `basic`, `bearer`, `ntlm`, `mtls` or `oauth2-cc`."},
	{attr: "basic_auth_user", key: "basic_auth_user", kind: kindString, desc: "User for `basic` and `ntlm` authentication."},
	{attr: "basic_auth_pass", key: "basic_auth_pass", kind: kindString, sensitive: true, desc: "Password for `basic` and `ntlm` authentication."},
	{attr: "bearer_token", key: "bearer_token", kind: kindString, sensitive: true, desc: "Token for `bearer` authentication."},
	{attr: "auth_domain", key: "authDomain", kind: kindString, desc: "Domain for `ntlm` authentication."},
	{attr: "auth_workstation", key: "authWorkstation", kind: kindString, desc: "Workstation for `ntlm` authentication."},
	{attr: "oauth_client_id", key: "oauth_client_id", kind: kindString, desc: "Client ID for `oauth2-cc` authentication."},
	{attr: "oauth_client_secret", key: "oauth_client_secret", kind: kindString, sensitive: true, desc: "Client secret for `oauth2-cc` authentication."},
	{attr: "oauth_token_url", key: "oauth_token_url", kind: kindString, desc: "Token endpoint for `oauth2-cc` authentication."},
	{attr: "oauth_scopes", key: "oauth_scopes", kind: kindString, desc: "Scopes for `oauth2-cc` authentication, separated by spaces."},
	{attr: "oauth_audience", key: "oauth_audience", kind: kindString, desc: "Audience for `oauth2-cc` authentication."},
	{attr: "oauth_auth_method", key: "oauth_auth_method", kind: kindStringDefault, def: "client_secret_basic", desc: "How the client authenticates to the token endpoint: `client_secret_basic` or `client_secret_post`."},
	{attr: "tls_ca", key: "tlsCa", kind: kindString, desc: "CA certificate (PEM) for `mtls` authentication."},
	{attr: "tls_cert", key: "tlsCert", kind: kindString, desc: "Client certificate (PEM) for `mtls` authentication."},
	{attr: "tls_key", key: "tlsKey", kind: kindString, sensitive: true, desc: "Client key (PEM) for `mtls` authentication."},
	{attr: "keyword", key: "keyword", kind: kindString, desc: "Text the response must contain (`keyword`, `grpc-keyword`)."},
	{attr: "invert_keyword", key: "invertKeyword", kind: kindBool, def: false, desc: "Report down when the response contains `keyword`."},
	{attr: "json_path", key: "jsonPath", kind: kindString, desc: "JSONata expression evaluated on the response (`json-query`)."},
	{attr: "json_path_operator", key: "jsonPathOperator", kind: kindString, desc: "Comparison of the expression's result with `expected_value`, e.g. `==`."},
	{attr: "expected_value", key: "expectedValue", kind: kindString, desc: "Value the expression's result is compared with (`json-query`)."},

	// Host based.
	{attr: "hostname", key: "hostname", kind: kindString, desc: "Host to check (`port`, `ping`, `dns`, `smtp`, `snmp`, `steam`, `gamedig`, `mqtt`, `radius`, `tailscale-ping`, `ntp`)."},
	{attr: "port", key: "port", kind: kindNullInt, desc: "Port to check."},
	{attr: "packet_size", key: "packetSize", kind: kindInt, def: 56, desc: "Ping packet size in bytes."},
	{attr: "ping_count", key: "ping_count", kind: kindInt, def: 1, desc: "Pings per check."},
	{attr: "ping_numeric", key: "ping_numeric", kind: kindBool, def: true, desc: "Ping by address without looking up host names."},
	{attr: "ping_per_request_timeout", key: "ping_per_request_timeout", kind: kindInt, def: 2, desc: "Seconds to wait for each ping."},
	{attr: "dns_resolve_type", key: "dns_resolve_type", kind: kindStringDefault, def: "A", desc: "DNS record type to look up."},
	{attr: "dns_resolve_server", key: "dns_resolve_server", kind: kindStringDefault, def: "1.1.1.1", desc: "DNS server to ask."},
	{attr: "smtp_security", key: "smtpSecurity", kind: kindString, desc: "SMTP connection security: `secure`, `starttls` or `nostarttls`."},
	{attr: "snmp_oid", key: "snmpOid", kind: kindString, desc: "OID to read (`snmp`)."},
	{attr: "snmp_version", key: "snmpVersion", kind: kindString, desc: "SNMP version: `1`, `2c` or `3`."},
	{attr: "location", key: "location", kind: kindStringDefault, def: "world", desc: "Where Globalping probes from (`globalping`)."},
	{attr: "protocol", key: "protocol", kind: kindString, desc: "Protocol of a `globalping` check."},
	{attr: "subtype", key: "subtype", kind: kindString, desc: "Check of a `globalping` monitor: `ping`, `http` or `dns`."},
	{attr: "ntp_stratum_threshold", key: "ntpStratumThreshold", kind: kindInt, def: 5, desc: "Highest NTP stratum that counts as up."},
	{attr: "ntp_time_offset_threshold", key: "ntpTimeOffsetThreshold", kind: kindInt, def: 1000, desc: "Largest NTP time offset in milliseconds that counts as up."},
	{attr: "ntp_root_dispersion_threshold", key: "ntpRootDispersionThreshold", kind: kindInt, def: 500, desc: "Largest NTP root dispersion in milliseconds that counts as up."},

	// Docker, push, services.
	{attr: "docker_container", key: "docker_container", kind: kindString, desc: "Container name or ID (`docker`)."},
	{attr: "docker_host_id", key: "docker_host", kind: kindNullInt, desc: "ID of the Docker host the container runs on (`docker`)."},
	{attr: "system_service_name", key: "system_service_name", kind: kindString, desc: "Service or process name (`system-service`, `pm2`)."},
	{attr: "remote_browser_id", key: "remote_browser", kind: kindNullInt, desc: "ID of the remote browser to check with (`real-browser`). Unset uses the server's own."},
	{attr: "screenshot_delay", key: "screenshot_delay", kind: kindInt, def: 0, desc: "Milliseconds to wait before the screenshot (`real-browser`)."},

	// WebSocket.
	{attr: "ws_subprotocol", key: "wsSubprotocol", kind: kindString, desc: "Subprotocol to ask for (`websocket-upgrade`)."},
	{attr: "ws_ignore_sec_websocket_accept_header", key: "wsIgnoreSecWebsocketAcceptHeader", kind: kindBool, def: false, desc: "Do not check the `Sec-WebSocket-Accept` header (`websocket-upgrade`)."},

	// MQTT.
	{attr: "mqtt_topic", key: "mqttTopic", kind: kindString, desc: "Topic to subscribe to."},
	{attr: "mqtt_success_message", key: "mqttSuccessMessage", kind: kindString, desc: "Message that counts as up."},
	{attr: "mqtt_check_type", key: "mqttCheckType", kind: kindStringDefault, def: "keyword", desc: "How the message is checked: `keyword` or `json-query`."},
	{attr: "mqtt_username", key: "mqttUsername", kind: kindString, desc: "MQTT user."},
	{attr: "mqtt_password", key: "mqttPassword", kind: kindString, sensitive: true, desc: "MQTT password."},
	{attr: "mqtt_websocket_path", key: "mqttWebsocketPath", kind: kindString, desc: "Path for MQTT over WebSocket."},

	// Databases.
	{attr: "database_connection_string", key: "databaseConnectionString", kind: kindString, sensitive: true, desc: "Connection string (`sqlserver`, `postgres`, `mysql`, `mongodb`, `redis`, `oracledb`)."},
	{attr: "database_query", key: "databaseQuery", kind: kindString, desc: "Query to run."},

	// gRPC.
	{attr: "grpc_url", key: "grpcUrl", kind: kindString, desc: "Address of the gRPC server (`grpc-keyword`)."},
	{attr: "grpc_protobuf", key: "grpcProtobuf", kind: kindString, desc: "Protobuf definition of the service."},
	{attr: "grpc_service_name", key: "grpcServiceName", kind: kindString, desc: "Service name."},
	{attr: "grpc_method", key: "grpcMethod", kind: kindString, desc: "Method to call."},
	{attr: "grpc_body", key: "grpcBody", kind: kindString, desc: "Request body as JSON."},
	{attr: "grpc_metadata", key: "grpcMetadata", kind: kindString, desc: "Metadata as JSON."},
	{attr: "grpc_enable_tls", key: "grpcEnableTls", kind: kindBool, def: false, desc: "Connect with TLS."},

	// RADIUS.
	{attr: "radius_username", key: "radiusUsername", kind: kindString, desc: "RADIUS user."},
	{attr: "radius_password", key: "radiusPassword", kind: kindString, sensitive: true, desc: "RADIUS password."},
	{attr: "radius_secret", key: "radiusSecret", kind: kindString, sensitive: true, desc: "RADIUS shared secret."},
	{attr: "radius_called_station_id", key: "radiusCalledStationId", kind: kindString, desc: "Called station ID."},
	{attr: "radius_calling_station_id", key: "radiusCallingStationId", kind: kindString, desc: "Calling station ID."},

	// Game servers.
	{attr: "game", key: "game", kind: kindString, desc: "GameDig game ID (`gamedig`)."},
	{attr: "gamedig_given_port_only", key: "gamedigGivenPortOnly", kind: kindBool, def: true, desc: "Query only the given port."},
	{attr: "gamedig_token", key: "gamedigToken", kind: kindString, sensitive: true, desc: "API token for games that need one (`gamedig`)."},

	// Kafka.
	{attr: "kafka_producer_topic", key: "kafkaProducerTopic", kind: kindString, desc: "Topic to produce to."},
	{attr: "kafka_producer_message", key: "kafkaProducerMessage", kind: kindString, desc: "Message to produce."},
	{attr: "kafka_producer_brokers", key: "kafkaProducerBrokers", kind: kindStringList, def: []string{}, desc: "Brokers as `host:port`."},
	{attr: "kafka_producer_ssl", key: "kafkaProducerSsl", kind: kindBool, def: false, desc: "Connect with TLS."},
	{attr: "kafka_producer_allow_auto_topic_creation", key: "kafkaProducerAllowAutoTopicCreation", kind: kindBool, def: false, desc: "Create the topic when it does not exist."},
	{attr: "kafka_producer_sasl_options", key: "kafkaProducerSaslOptions", kind: kindJSONValue, def: `{"mechanism":"None"}`, sensitive: true, desc: "SASL settings as JSON, e.g. `{\"mechanism\":\"plain\",\"username\":\"u\",\"password\":\"p\"}`."},

	// RabbitMQ.
	{attr: "rabbitmq_nodes", key: "rabbitmqNodes", kind: kindStringList, def: []string{}, desc: "Management API addresses of the nodes."},
	{attr: "rabbitmq_username", key: "rabbitmqUsername", kind: kindString, desc: "RabbitMQ user."},
	{attr: "rabbitmq_password", key: "rabbitmqPassword", kind: kindString, sensitive: true, desc: "RabbitMQ password."},

	// SSH and SFTP.
	{attr: "ssh_auth_method", key: "sshAuthMethod", kind: kindStringDefault, def: "password", desc: "SSH authentication: `password` or `key`."},
	{attr: "ssh_username", key: "sshUsername", kind: kindString, desc: "SSH user (`sftp`)."},
	{attr: "ssh_password", key: "sshPassword", kind: kindString, sensitive: true, desc: "SSH password."},
	{attr: "ssh_private_key", key: "sshPrivateKey", kind: kindString, sensitive: true, desc: "SSH private key (PEM)."},
	{attr: "ssh_passphrase", key: "sshPassphrase", kind: kindString, sensitive: true, desc: "Passphrase of the private key."},
	{attr: "sftp_path", key: "sftpPath", kind: kindString, desc: "Path to check on the server (`sftp`)."},
}

func (f monitorField) schemaAttribute() schema.Attribute {
	switch f.kind {
	case kindString:
		return schema.StringAttribute{
			Optional:            true,
			Sensitive:           f.sensitive,
			MarkdownDescription: f.desc,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	case kindStringDefault:
		return schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Sensitive:           f.sensitive,
			MarkdownDescription: f.desc + fmt.Sprintf(" Defaults to `%s`.", f.def),
			Default:             stringdefault.StaticString(f.def.(string)),
		}
	case kindInt:
		return schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: f.desc + fmt.Sprintf(" Defaults to `%d`.", f.def),
			Default:             int64default.StaticInt64(int64(f.def.(int))),
			Validators:          []validator.Int64{int64validator.AtLeast(f.min)},
		}
	case kindNullInt:
		return schema.Int64Attribute{
			Optional:            true,
			MarkdownDescription: f.desc,
			Validators:          []validator.Int64{int64validator.AtLeast(1)},
		}
	case kindFloat:
		return schema.Float64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: f.desc + fmt.Sprintf(" Defaults to `%g`.", f.def),
			Default:             float64default.StaticFloat64(f.def.(float64)),
		}
	case kindBool:
		return schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: f.desc + fmt.Sprintf(" Defaults to `%t`.", f.def),
			Default:             booldefault.StaticBool(f.def.(bool)),
		}
	case kindStringList:
		return schema.ListAttribute{
			ElementType:         types.StringType,
			Optional:            true,
			Computed:            true,
			MarkdownDescription: f.desc + fmt.Sprintf(" Defaults to `%s`.", mustJSON(f.def)),
			Default:             listdefault.StaticValue(stringList(f.def.([]string))),
		}
	case kindJSONText:
		return schema.StringAttribute{
			Optional:            true,
			Sensitive:           f.sensitive,
			MarkdownDescription: f.desc,
			Validators:          []validator.String{jsonValidator{}},
		}
	default: // kindJSONValue
		return schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Sensitive:           f.sensitive,
			MarkdownDescription: f.desc + fmt.Sprintf(" Defaults to `%s`.", f.def),
			Default:             stringdefault.StaticString(f.def.(string)),
			Validators:          []validator.String{jsonValidator{}},
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)

	return string(b)
}

// requestFields reads the table's attributes from a plan into the server's
// field names.
func requestFields(ctx context.Context, plan tfsdk.Plan, diags *diag.Diagnostics) map[string]any {
	out := make(map[string]any, len(monitorFields))

	for _, f := range monitorFields {
		p := path.Root(f.attr)

		switch f.kind {
		case kindString, kindStringDefault, kindJSONText, kindJSONValue:
			var v types.String

			diags.Append(plan.GetAttribute(ctx, p, &v)...)

			switch {
			case v.IsNull() || v.IsUnknown():
				out[f.key] = f.empty()
			case f.kind == kindJSONValue:
				out[f.key] = json.RawMessage(v.ValueString())
			default:
				out[f.key] = v.ValueString()
			}
		case kindInt, kindNullInt:
			var v types.Int64

			diags.Append(plan.GetAttribute(ctx, p, &v)...)

			if v.IsNull() || v.IsUnknown() {
				out[f.key] = nil
			} else {
				out[f.key] = v.ValueInt64()
			}
		case kindFloat:
			var v types.Float64

			diags.Append(plan.GetAttribute(ctx, p, &v)...)
			out[f.key] = v.ValueFloat64()
		case kindBool:
			var v types.Bool

			diags.Append(plan.GetAttribute(ctx, p, &v)...)
			out[f.key] = v.ValueBool()
		case kindStringList:
			var v types.List

			diags.Append(plan.GetAttribute(ctx, p, &v)...)
			out[f.key] = stringValues(ctx, v, diags)
		}
	}

	return out
}

// stateGetter reads the prior value of an attribute, so JSON that only
// differs in layout keeps the text the configuration has.
type stateGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

// writeFields sets the table's attributes in the state from a monitor.
func writeFields(ctx context.Context, m kuma.Monitor, prior stateGetter, state *tfsdk.State, diags *diag.Diagnostics) {
	for _, f := range monitorFields {
		v, err := f.value(ctx, m[f.key], prior)
		if err != nil {
			diags.AddAttributeError(path.Root(f.attr), "Unexpected value from Uptime Kuma", err.Error())

			continue
		}

		diags.Append(state.SetAttribute(ctx, path.Root(f.attr), v)...)
	}
}

func (f monitorField) value(ctx context.Context, raw json.RawMessage, prior stateGetter) (attr.Value, error) {
	isNull := len(raw) == 0 || string(raw) == "null"

	switch f.kind {
	case kindString, kindStringDefault:
		s, err := flexString(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.key, err)
		}

		if f.kind == kindString {
			return nullIfEmpty(s), nil
		}

		return types.StringValue(s), nil
	case kindInt, kindNullInt:
		if isNull {
			if f.kind == kindInt {
				return types.Int64Value(0), nil
			}

			return types.Int64Null(), nil
		}

		var n kuma.Int
		if err := json.Unmarshal(raw, &n); err != nil {
			return nil, fmt.Errorf("%s: %w", f.key, err)
		}

		return types.Int64Value(int64(n)), nil
	case kindFloat:
		if isNull {
			return types.Float64Value(0), nil
		}

		s, err := flexString(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.key, err)
		}

		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: not a number: %s", f.key, raw)
		}

		return types.Float64Value(n), nil
	case kindBool:
		var b kuma.Bool
		if !isNull {
			if err := json.Unmarshal(raw, &b); err != nil {
				return nil, fmt.Errorf("%s: %w", f.key, err)
			}
		}

		return types.BoolValue(bool(b)), nil
	case kindStringList:
		var list []string
		if !isNull {
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf("%s: %w", f.key, err)
			}
		}

		return stringList(list), nil
	case kindJSONText:
		s, err := flexString(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.key, err)
		}

		if s == "" {
			return types.StringNull(), nil
		}

		return keepPriorJSON(ctx, f.attr, s, prior), nil
	default: // kindJSONValue
		if isNull {
			return types.StringValue(f.def.(string)), nil
		}

		return keepPriorJSON(ctx, f.attr, string(raw), prior), nil
	}
}

// keepPriorJSON returns the prior text when it means the same JSON as got,
// and got otherwise.
func keepPriorJSON(ctx context.Context, attrName, got string, prior stateGetter) types.String {
	if prior != nil {
		var p types.String
		if !prior.GetAttribute(ctx, path.Root(attrName), &p).HasError() && !p.IsNull() && !p.IsUnknown() {
			if jsonEqual(p.ValueString(), got) {
				return p
			}
		}
	}

	return types.StringValue(compactJSON(got))
}

func jsonEqual(a, b string) bool {
	var va, vb any
	if json.Unmarshal([]byte(a), &va) != nil || json.Unmarshal([]byte(b), &vb) != nil {
		return a == b
	}

	return mustJSON(va) == mustJSON(vb)
}

func compactJSON(s string) string {
	var buf bytes.Buffer
	if json.Compact(&buf, []byte(s)) != nil {
		return s
	}

	return buf.String()
}

// flexString reads text the server may also send as a number or null.
func flexString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, nil
	}

	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		return n.String(), nil
	}

	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		return strconv.FormatBool(b), nil
	}

	return "", fmt.Errorf("not text: %s", raw)
}

// jsonValidator accepts only valid JSON.
type jsonValidator struct{}

func (jsonValidator) Description(_ context.Context) string {
	return "must be valid JSON"
}

func (v jsonValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jsonValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if !json.Valid([]byte(req.ConfigValue.ValueString())) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON", "The value must be valid JSON.")
	}
}
