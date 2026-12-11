package cosmo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/message"

	"github.com/wundergraph/skills/cli/internal/output"
)

const routerSchemaID = "https://raw.githubusercontent.com/wundergraph/cosmo/main/router/pkg/config/config.schema.json"

var (
	compiledRouterSchemaOnce sync.Once
	compiledRouterSchema     *jsonschema.Schema
	compiledRouterSchemaErr  error
	hostnameRegexRFC1123     = regexp.MustCompile(`^([a-zA-Z0-9]{1}[a-zA-Z0-9-]{0,62}){1}(\.[a-zA-Z0-9]{1}[a-zA-Z0-9-]{0,62})*?$`)
	httpHeaderRegex          = regexp.MustCompile(`^[!#$%&'*+\-.^_` + "`" + `|~0-9A-Za-z]+$`)
)

type customErrKind struct {
	message string
	keyword string
}

func (e customErrKind) KeywordPath() []string                     { return []string{e.keyword} }
func (e customErrKind) LocalizedString(_ *message.Printer) string { return e.message }
func hasEnvPlaceholder(s string) bool                             { return strings.Contains(s, "${") }

type durationExt struct {
	min time.Duration
	max time.Duration
}

func (d durationExt) Validate(ctx *jsonschema.ValidatorContext, v any) {
	val, ok := v.(string)
	if !ok {
		ctx.AddError(&customErrKind{fmt.Sprintf("invalid duration, given %v", v), "duration"})
		return
	}
	if hasEnvPlaceholder(val) {
		return
	}
	dur, err := time.ParseDuration(val)
	if err != nil {
		ctx.AddError(&customErrKind{fmt.Sprintf("invalid duration %q", val), "duration"})
		return
	}
	if d.min > 0 && dur < d.min {
		ctx.AddError(&customErrKind{fmt.Sprintf("duration %s must be >= %s", dur, d.min), "duration"})
		return
	}
	if d.max > 0 && dur > d.max {
		ctx.AddError(&customErrKind{fmt.Sprintf("duration %s must be <= %s", dur, d.max), "duration"})
		return
	}
}

func goDurationVocab() (*jsonschema.Vocabulary, error) {
	const vocabURL = "http://wundergraph.com/meta/duration"
	metaSchema, err := jsonschema.UnmarshalJSON(strings.NewReader(`{
		"properties": {
			"duration": {
				"type": "object",
				"additionalProperties": false,
				"properties": {
					"minimum": {"type": "string"},
					"maximum": {"type": "string"}
				}
			}
		}
	}`))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(vocabURL, metaSchema); err != nil {
		return nil, err
	}
	sch, err := c.Compile(vocabURL)
	if err != nil {
		return nil, err
	}
	return &jsonschema.Vocabulary{
		URL:    vocabURL,
		Schema: sch,
		Compile: func(_ *jsonschema.CompilerContext, m map[string]any) (jsonschema.SchemaExt, error) {
			raw, ok := m["duration"]
			if !ok {
				return nil, nil
			}
			mm, ok := raw.(map[string]any)
			if !ok {
				return durationExt{}, nil
			}
			var minD, maxD time.Duration
			if s, ok := mm["minimum"].(string); ok {
				d, err := time.ParseDuration(s)
				if err != nil {
					return nil, err
				}
				minD = d
			}
			if s, ok := mm["maximum"].(string); ok {
				d, err := time.ParseDuration(s)
				if err != nil {
					return nil, err
				}
				maxD = d
			}
			return durationExt{min: minD, max: maxD}, nil
		},
	}, nil
}

type humanBytesExt struct {
	min uint64
	max uint64
}

func (b humanBytesExt) Validate(ctx *jsonschema.ValidatorContext, v any) {
	val, ok := v.(string)
	if !ok {
		ctx.AddError(&customErrKind{fmt.Sprintf("invalid bytes string, given %v", v), "bytes"})
		return
	}
	if hasEnvPlaceholder(val) {
		return
	}
	parsed, err := humanize.ParseBytes(val)
	if err != nil {
		ctx.AddError(&customErrKind{fmt.Sprintf("invalid bytes string %q", val), "bytes"})
		return
	}
	if b.min > 0 && parsed < b.min {
		ctx.AddError(&customErrKind{fmt.Sprintf("bytes must be >= %s", humanize.Bytes(b.min)), "bytes"})
		return
	}
	if b.max > 0 && parsed > b.max {
		ctx.AddError(&customErrKind{fmt.Sprintf("bytes must be <= %s", humanize.Bytes(b.max)), "bytes"})
		return
	}
}

func humanBytesVocab() (*jsonschema.Vocabulary, error) {
	const vocabURL = "http://wundergraph.com/meta/humanBytes"
	metaSchema, err := jsonschema.UnmarshalJSON(strings.NewReader(`{
		"properties": {
			"bytes": {
				"type": "object",
				"additionalProperties": false,
				"properties": {
					"minimum": {"type": "string"},
					"maximum": {"type": "string"}
				}
			}
		}
	}`))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(vocabURL, metaSchema); err != nil {
		return nil, err
	}
	sch, err := c.Compile(vocabURL)
	if err != nil {
		return nil, err
	}
	return &jsonschema.Vocabulary{
		URL:    vocabURL,
		Schema: sch,
		Compile: func(_ *jsonschema.CompilerContext, m map[string]any) (jsonschema.SchemaExt, error) {
			raw, ok := m["bytes"]
			if !ok {
				return nil, nil
			}
			mm, ok := raw.(map[string]any)
			if !ok {
				return humanBytesExt{}, nil
			}
			var minB, maxB uint64
			if s, ok := mm["minimum"].(string); ok {
				n, err := humanize.ParseBytes(s)
				if err != nil {
					return nil, err
				}
				minB = n
			}
			if s, ok := mm["maximum"].(string); ok {
				n, err := humanize.ParseBytes(s)
				if err != nil {
					return nil, err
				}
				maxB = n
			}
			return humanBytesExt{min: minB, max: maxB}, nil
		},
	}, nil
}

func getCompiledRouterSchema() (*jsonschema.Schema, error) {
	compiledRouterSchemaOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(embeddedRouterConfigSchema))
		if err != nil {
			compiledRouterSchemaErr = err
			return
		}
		c := jsonschema.NewCompiler()
		c.AssertFormat()
		c.AssertVocabs()
		c.RegisterFormat(&jsonschema.Format{Name: "go-duration", Validate: fmtGoDuration})
		c.RegisterFormat(&jsonschema.Format{Name: "bytes-string", Validate: fmtBytesString})
		c.RegisterFormat(&jsonschema.Format{Name: "url", Validate: fmtURL})
		c.RegisterFormat(&jsonschema.Format{Name: "http-url", Validate: fmtHTTPURL})
		c.RegisterFormat(&jsonschema.Format{Name: "file-path", Validate: fmtPathString})
		c.RegisterFormat(&jsonschema.Format{Name: "directory-path", Validate: fmtPathString})
		c.RegisterFormat(&jsonschema.Format{Name: "x-uri", Validate: fmtXURI})
		c.RegisterFormat(&jsonschema.Format{Name: "hostname-port", Validate: fmtHostnamePort})
		c.RegisterFormat(&jsonschema.Format{Name: "http-header", Validate: fmtHTTPHeader})

		durV, err := goDurationVocab()
		if err != nil {
			compiledRouterSchemaErr = err
			return
		}
		bytesV, err := humanBytesVocab()
		if err != nil {
			compiledRouterSchemaErr = err
			return
		}
		c.RegisterVocabulary(durV)
		c.RegisterVocabulary(bytesV)

		if err := c.AddResource(routerSchemaID, doc); err != nil {
			compiledRouterSchemaErr = err
			return
		}
		compiledRouterSchema, compiledRouterSchemaErr = c.Compile(routerSchemaID)
	})
	return compiledRouterSchema, compiledRouterSchemaErr
}

func fmtGoDuration(a any) error {
	s, ok := a.(string)
	if !ok {
		return errors.New("invalid duration")
	}
	if hasEnvPlaceholder(s) {
		return nil
	}
	_, err := time.ParseDuration(s)
	return err
}

func fmtBytesString(a any) error {
	s, ok := a.(string)
	if !ok {
		return errors.New("invalid bytes string")
	}
	if hasEnvPlaceholder(s) {
		return nil
	}
	_, err := humanize.ParseBytes(s)
	return err
}

func fmtURL(a any) error {
	s, ok := a.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return errors.New("invalid URL")
	}
	if hasEnvPlaceholder(s) {
		return nil
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "file:/") {
		return errors.New("invalid URL")
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return errors.New("invalid URL")
	}
	if u.Host == "" && u.Fragment == "" && u.Opaque == "" {
		return errors.New("invalid URL")
	}
	return nil
}

func fmtHTTPURL(a any) error {
	s, ok := a.(string)
	if !ok {
		return errors.New("invalid HTTP URL")
	}
	if hasEnvPlaceholder(s) {
		return nil
	}
	if err := fmtURL(s); err != nil {
		return err
	}
	u, err := url.Parse(strings.ToLower(s))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("invalid HTTP URL")
	}
	return nil
}

func fmtPathString(a any) error {
	s, ok := a.(string)
	if !ok || strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) {
		return errors.New("invalid path")
	}
	return nil
}

func fmtXURI(a any) error {
	s, ok := a.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return errors.New("invalid URI")
	}
	if hasEnvPlaceholder(s) {
		return nil
	}
	if i := strings.Index(s, "#"); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return errors.New("invalid URI")
	}
	_, err := url.ParseRequestURI(s)
	return err
}

func fmtHostnamePort(a any) error {
	s, ok := a.(string)
	if !ok {
		return errors.New("invalid hostname:port")
	}
	if hasEnvPlaceholder(s) {
		return nil
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return err
	}
	portNum, err := strconv.ParseInt(port, 10, 32)
	if err != nil || portNum < 1 || portNum > 65535 {
		return errors.New("invalid port")
	}
	if host != "" && net.ParseIP(host) == nil && !hostnameRegexRFC1123.MatchString(host) {
		return errors.New("invalid hostname")
	}
	return nil
}

func fmtHTTPHeader(a any) error {
	s, ok := a.(string)
	if !ok || !httpHeaderRegex.MatchString(s) {
		return errors.New("invalid HTTP header name")
	}
	return nil
}

// validateWithCompiledRouterSchema runs full JSON Schema Draft 2020-12 validation
// against the embedded upstream Cosmo Router config.schema.json.
func validateWithCompiledRouterSchema(cfg map[string]any, file string, diags *[]output.Diagnostic) {
	sch, err := getCompiledRouterSchema()
	if err != nil {
		*diags = append(*diags, output.Diagnostic{
			File:     file,
			Severity: "error",
			Rule:     "ROUTER_SCHEMA_COMPILE_ERROR",
			Message:  err.Error(),
		})
		return
	}

	// Normalize YAML-decoded maps/ints into JSON-native values via jsonschema.UnmarshalJSON
	jsonBytes, err := json.Marshal(cfg)
	if err != nil {
		*diags = append(*diags, output.Diagnostic{
			File:     file,
			Severity: "error",
			Rule:     "ROUTER_CONFIG_ENCODE_ERROR",
			Message:  err.Error(),
		})
		return
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(jsonBytes))
	if err != nil {
		*diags = append(*diags, output.Diagnostic{
			File:     file,
			Severity: "error",
			Rule:     "ROUTER_CONFIG_ENCODE_ERROR",
			Message:  err.Error(),
		})
		return
	}

	valErr := sch.Validate(inst)
	if valErr == nil {
		return
	}
	var ve *jsonschema.ValidationError
	if !errors.As(valErr, &ve) {
		*diags = append(*diags, output.Diagnostic{
			File:     file,
			Severity: "error",
			Rule:     "ROUTER_SCHEMA_VALIDATION_ERROR",
			Message:  valErr.Error(),
		})
		return
	}
	collectSchemaLeafDiagnostics(ve, file, diags)
}

func collectSchemaLeafDiagnostics(ve *jsonschema.ValidationError, file string, diags *[]output.Diagnostic) {
	if len(ve.Causes) > 0 {
		for _, c := range ve.Causes {
			collectSchemaLeafDiagnostics(c, file, diags)
		}
		return
	}
	coord := strings.Join(ve.InstanceLocation, ".")
	msg := ve.ErrorKind.LocalizedString(message.NewPrinter(message.MatchLanguage("en")))
	rule := "ROUTER_SCHEMA_VALIDATION_ERROR"
	hint := "Check upstream Cosmo Router config.schema.json for the allowed schema at this path."

	lowMsg := strings.ToLower(msg)
	switch {
	case strings.Contains(lowMsg, "additional properties"):
		rule = "ROUTER_UNKNOWN_CONFIG_KEY"
		// Qualify single additional property into coordinate (e.g. security.totally_bogus)
		if firstQ := strings.Index(msg, "'"); firstQ >= 0 {
			if secondQ := strings.Index(msg[firstQ+1:], "'"); secondQ >= 0 {
				prop := msg[firstQ+1 : firstQ+1+secondQ]
				if !strings.Contains(prop, ",") && !strings.Contains(msg[firstQ+1+secondQ+1:], "'") {
					if coord == "" {
						coord = prop
					} else {
						coord = coord + "." + prop
					}
				}
			}
		}
		if coord == "web_socket" || coord == "websockets" {
			hint = "Use `websocket` (not `" + coord + "`) in Cosmo Router config.yaml."
		} else if strings.HasPrefix(coord, "apollo_router_compatibility_flags") {
			rule = "ROUTER_UNKNOWN_APOLLO_COMPAT_FLAG"
			if strings.Contains(msg, "use_graphql_validation_failed_status") {
				hint = "Move `use_graphql_validation_failed_status` under `apollo_compatibility_flags` (not `apollo_router_compatibility_flags`)."
			} else {
				hint = "Valid keys under `apollo_router_compatibility_flags` are `subrequest_http_error`, `replace_invalid_var_errors`, `skip_null_variables_error`, `cache_control_any_public`."
			}
		}
	case strings.Contains(lowMsg, "missing property") || strings.Contains(lowMsg, "missing properties"):
		rule = "ROUTER_MISSING_REQUIRED_PROPERTY"
		hint = "Add all required fields defined by Cosmo Router config.schema.json at " + coord + "."
	case strings.Contains(lowMsg, "value must be one of"):
		rule = "ROUTER_INVALID_ENUM_VALUE"
	case strings.Contains(lowMsg, "is not valid") && strings.Contains(lowMsg, "format"):
		rule = "ROUTER_INVALID_FORMAT"
	case strings.Contains(lowMsg, "got ") && strings.Contains(lowMsg, "want "):
		rule = "ROUTER_INVALID_TYPE"
	}

	*diags = append(*diags, output.Diagnostic{
		File:       file,
		Coordinate: coord,
		Severity:   "error",
		Rule:       rule,
		Message:    msg,
		Hint:       hint,
	})
}
