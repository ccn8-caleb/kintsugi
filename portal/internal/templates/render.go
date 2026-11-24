package templates

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/template"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
	"go.yaml.in/yaml/v3"
)

// Template delimiters. {{ }} would collide with GitHub Actions (${{ github.sha }})
// and Helm; [[ ]] with Bash tests in CI scripts.
const (
	leftDelim  = "{{%"
	rightDelim = "%}}"
	// maxRenderedBytes bounds one rendered block or path.
	maxRenderedBytes = 1 << 20
)

// funcs is the complete set of functions available in templates.
var funcs = template.FuncMap{
	"quote":      strconv.Quote,
	"yamlString": yamlString,
	"hclString":  hclString,
	"lower":      strings.ToLower,
	"upper":      strings.ToUpper,
	"default": func(def, v any) any {
		if v == nil || v == "" {
			return def
		}
		return v
	},
}

// yamlString renders v as a safe YAML scalar (quoted when needed).
func yamlString(v any) (string, error) {
	out, err := yaml.Marshal(fmt.Sprint(v))
	return strings.TrimSuffix(string(out), "\n"), err
}

// hclString renders v as an HCL string literal.
func hclString(v any) string {
	return string(hclwrite.TokensForValue(cty.StringVal(fmt.Sprint(v))).Bytes())
}

// renderText executes text as a template with the given values. Missing
// parameters are errors, never empty strings.
func renderText(name, text string, values map[string]any) (string, error) {
	tmpl, err := template.New(name).Delims(leftDelim, rightDelim).Option("missingkey=error").Funcs(funcs).Parse(text)
	if err != nil {
		return "", cleanTemplateError(err)
	}
	var buf limitedBuffer
	if err := tmpl.Execute(&buf, values); err != nil {
		return "", cleanTemplateError(err)
	}
	return buf.String(), nil
}

// renderTextParseOnly checks template syntax without executing it.
func renderTextParseOnly(name, text string) (*template.Template, error) {
	tmpl, err := template.New(name).Delims(leftDelim, rightDelim).Option("missingkey=error").Funcs(funcs).Parse(text)
	if err != nil {
		return nil, cleanTemplateError(err)
	}
	return tmpl, nil
}

// limitedBuffer refuses to grow past maxRenderedBytes.
type limitedBuffer struct{ bytes.Buffer }

var errTooLarge = errors.New("rendered text is larger than 1 MiB")

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxRenderedBytes {
		return 0, errTooLarge
	}
	return b.Buffer.Write(p)
}

// cleanTemplateError trims Go's "template: name:" prefixes to the useful part.
func cleanTemplateError(err error) error {
	// Go reports "template: <name>:<line>[:<col>]: <message>"; keep the line.
	msg := err.Error()
	if strings.HasPrefix(msg, "template: ") {
		if parts := strings.SplitN(msg, ": ", 3); len(parts) == 3 {
			msg = parts[2]
			if loc := strings.Split(parts[1], ":"); len(loc) >= 2 {
				msg = "line " + loc[1] + ": " + msg
			}
		}
	}
	msg = strings.ReplaceAll(msg, `map has no entry for key`, `unknown parameter`)
	return errors.New(msg)
}

// RenderBlock renders one block's text on its own (e.g. to insert at a cursor
// in an editor), with defaults and type checks applied as in Render. problems
// maps parameter names to messages; err reports a template error.
func RenderBlock(b Block, values map[string]any) (text string, resolved map[string]any, problems map[string]string, err error) {
	resolved, problems = Resolve(b.Params, values)
	if len(problems) > 0 {
		return "", resolved, problems, nil
	}
	text, err = renderText(b.Slug, b.Body, resolved)
	return text, resolved, nil, err
}
