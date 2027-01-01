package cosmo

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestValidateRouterConfigEnvPlaceholders(t *testing.T) {
	const quoted = "ROUTER_QUOTED_ENV_PLACEHOLDER"
	responseCache := `response_cache:
  enabled: true
  storage:
    provider_id: "cache"
  invalidation:
    endpoint:
      enabled: true
      shared_key: "${V}"
`
	executionConfig := `execution_config:
  file:
    path: "./config.json"
    watch: true
    watch_interval: "${V}"
`
	kafka := `events:
  providers:
    kafka:
      - id: "orders"
        brokers: ["localhost:9092"]
        authentication:
          sasl_scram:
            username: "user"
            password: "${PASSWORD}"
            mechanism: "${V}"
`
	mergeKey := `traffic_shaping:
  subgraphs:
    a: &shared
      request_timeout: "${V}"
    b:
      <<: *shared
`

	tests := []struct {
		name, yaml, value string
		errors, warnings  []string
	}{
		{"enum", "log_level: \"${V}\"\n", "debug", nil, []string{"log_level"}},
		{"enum without braces", "log_level: $V\n", "debug", nil, []string{"log_level"}},
		{"minimum length", responseCache, strings.Repeat("k", 32), nil, []string{"response_cache.invalidation.endpoint.shared_key"}},
		{"duration", "poll_interval: \"${V}\"\n", "10s", nil, []string{"poll_interval"}},
		{"format", "listen_addr: \"${V}\"\n", "localhost:3002", nil, []string{"listen_addr"}},
		{"string without constraints", "graph:\n  token: \"${V}\"\n", "token", nil, nil},
		{"boolean", "playground_enabled: ${V}\n", "true", nil, []string{"playground_enabled"}},
		{"quoted boolean", "playground_enabled: \"${V}\"\n", "true", []string{quoted}, nil},
		{"single-quoted boolean", "playground_enabled: '${V}'\n", "true", []string{quoted}, nil},
		{"integer", "traffic_shaping:\n  all:\n    max_idle_conns: ${V}\n", "5", nil, []string{"traffic_shaping.all.max_idle_conns"}},
		{"quoted integer", "traffic_shaping:\n  all:\n    max_idle_conns: \"${V}\"\n", "5", []string{quoted}, nil},
		{"first oneOf branch", executionConfig, "10s", nil, []string{"execution_config.file.watch_interval"}},
		{"second oneOf branch", kafka, "SCRAM-SHA-512", nil, []string{"events.providers.kafka.0.authentication.sasl_scram.mechanism"}},
		{"merge key", mergeKey, "10s", nil, []string{"traffic_shaping.subgraphs.a.request_timeout", "traffic_shaping.subgraphs.b.request_timeout"}},
		{"unknown key next to a placeholder", "log_level: \"${V}\"\nweb_socket:\n  enabled: true\n", "debug", []string{"ROUTER_UNKNOWN_CONFIG_KEY"}, []string{"log_level"}},
		{"invalid literal", "log_level: \"verbose\"\n", "", []string{"ROUTER_INVALID_ENUM_VALUE"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := "version: \"1\"\n" + tt.yaml
			rep := ValidateRouterConfig([]byte(raw), "config.yaml", "")

			var rules, warned []string
			for _, d := range rep.Diagnostics {
				rules = append(rules, d.Rule)
			}
			for _, w := range rep.Warnings {
				if w.Rule != "ROUTER_UNCHECKED_ENV_PLACEHOLDER" {
					t.Errorf("unexpected warning %s: %s", w.Rule, w.Message)
				}
				warned = append(warned, w.Coordinate)
			}
			slices.Sort(warned)
			if !slices.Equal(rules, tt.errors) {
				t.Errorf("error rules = %v, want %v (%+v)", rules, tt.errors, rep.Diagnostics)
			}
			if !slices.Equal(warned, tt.warnings) {
				t.Errorf("warnings = %v, want %v", warned, tt.warnings)
			}

			// The router substitutes variables, then validates. With a valid value, both must agree.
			expanded := os.Expand(raw, func(string) string { return tt.value })
			if got := ValidateRouterConfig([]byte(expanded), "config.yaml", ""); got.Valid != rep.Valid {
				t.Errorf("valid = %t with the placeholder, %t after substitution: %+v", rep.Valid, got.Valid, got.Diagnostics)
			}
		})
	}
}

func TestEnvPlaceholderWarningOmitsSurroundingText(t *testing.T) {
	rep := ValidateRouterConfig([]byte("version: \"1\"\nlisten_addr: \"s3cret${PORT}\"\n"), "config.yaml", "")
	if !rep.Valid || len(rep.Warnings) != 1 {
		t.Fatalf("expected one warning and no errors, got %+v", rep)
	}
	if msg := rep.Warnings[0].Message; strings.Contains(msg, "s3cret") || !strings.Contains(msg, "${PORT}") {
		t.Errorf("warning must name only the placeholder, got %q", msg)
	}
}
