package templates

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"unicode/utf8"
)

// Schema is the supported subset of JSON Schema for parameters:
//
//	{"type": "object",
//	 "properties": {"app": {"type": "string", "pattern": "^[a-z][a-z0-9-]*$"}, ...},
//	 "required": ["app"]}
type Schema struct {
	Properties map[string]Param `json:"properties,omitempty"`
	Required   []string         `json:"required,omitempty"`
}

// Param describes one parameter.
type Param struct {
	Type        string   `json:"type"` // string | integer | number | boolean
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Default     any      `json:"default,omitempty"`
	Enum        []any    `json:"enum,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	MinLength   *int     `json:"minLength,omitempty"`
	MaxLength   *int     `json:"maxLength,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
}

var paramNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// CheckSchema reports problems in a schema itself (used when saving a block or template).
func CheckSchema(s Schema) []string {
	var problems []string
	for _, name := range sortedKeys(s.Properties) {
		p := s.Properties[name]
		if !paramNamePattern.MatchString(name) {
			problems = append(problems, fmt.Sprintf("parameter %q: names must be letters, digits and underscores (so they can be used as {{%% .%s %%}})", name, name))
		}
		switch p.Type {
		case "string", "integer", "number", "boolean":
		default:
			problems = append(problems, fmt.Sprintf("parameter %q: unsupported type %q (string, integer, number, boolean)", name, p.Type))
			continue
		}
		if p.Pattern != "" {
			if _, err := regexp.Compile(p.Pattern); err != nil {
				problems = append(problems, fmt.Sprintf("parameter %q: invalid pattern: %v", name, err))
			}
		}
		if p.Default != nil {
			if _, msg := coerce(p, p.Default); msg != "" {
				problems = append(problems, fmt.Sprintf("parameter %q: default %v", name, msg))
			}
		}
	}
	for _, r := range s.Required {
		if _, ok := s.Properties[r]; !ok {
			problems = append(problems, fmt.Sprintf("required parameter %q is not defined", r))
		}
	}
	return problems
}

// Resolve validates values against the schema, applies defaults and converts
// values to their declared types. Unknown values are an error (they are almost
// always typos). It returns the resolved values and a message per bad parameter.
func Resolve(s Schema, values map[string]any) (map[string]any, map[string]string) {
	out := map[string]any{}
	errs := map[string]string{}
	required := map[string]bool{}
	for _, r := range s.Required {
		required[r] = true
	}
	for name := range values {
		if _, ok := s.Properties[name]; !ok {
			errs[name] = "unknown parameter"
		}
	}
	for name, p := range s.Properties {
		v, given := values[name]
		if !given || v == nil || v == "" {
			if p.Default != nil {
				v = p.Default
			} else if required[name] {
				errs[name] = "is required"
				continue
			} else {
				continue
			}
		}
		converted, msg := coerce(p, v)
		if msg != "" {
			errs[name] = msg
			continue
		}
		out[name] = converted
	}
	return out, errs
}

// coerce converts v to p's type and checks its constraints. Strings are
// accepted for every type (form inputs and bindings arrive as strings).
func coerce(p Param, v any) (any, string) {
	var out any
	switch p.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Sprintf("must be text, got %v", v)
		}
		n := utf8.RuneCountInString(s)
		if p.MinLength != nil && n < *p.MinLength {
			return nil, fmt.Sprintf("must be at least %d characters", *p.MinLength)
		}
		if p.MaxLength != nil && n > *p.MaxLength {
			return nil, fmt.Sprintf("must be at most %d characters", *p.MaxLength)
		}
		if p.Pattern != "" {
			re, err := regexp.Compile(p.Pattern)
			if err != nil || !re.MatchString(s) {
				return nil, fmt.Sprintf("must match %s", p.Pattern)
			}
		}
		out = s
	case "integer", "number":
		f, ok := toFloat(v)
		if !ok {
			return nil, fmt.Sprintf("must be a number, got %v", v)
		}
		if p.Type == "integer" {
			if f != math.Trunc(f) {
				return nil, "must be a whole number"
			}
		}
		if p.Minimum != nil && f < *p.Minimum {
			return nil, fmt.Sprintf("must be at least %v", *p.Minimum)
		}
		if p.Maximum != nil && f > *p.Maximum {
			return nil, fmt.Sprintf("must be at most %v", *p.Maximum)
		}
		if p.Type == "integer" {
			out = int64(f)
		} else {
			out = f
		}
	case "boolean":
		switch b := v.(type) {
		case bool:
			out = b
		case string:
			parsed, err := strconv.ParseBool(b)
			if err != nil {
				return nil, "must be true or false"
			}
			out = parsed
		default:
			return nil, "must be true or false"
		}
	default:
		return nil, fmt.Sprintf("has unsupported type %q", p.Type)
	}
	if len(p.Enum) > 0 && !inEnum(p.Enum, out) {
		return nil, fmt.Sprintf("must be one of %v", p.Enum)
	}
	return out, ""
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	}
	return 0, false
}

func inEnum(enum []any, v any) bool {
	for _, e := range enum {
		if fmt.Sprint(e) == fmt.Sprint(v) {
			return true
		}
		if ef, ok := toFloat(e); ok {
			if vf, ok := toFloat(v); ok && ef == vf {
				return true
			}
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
