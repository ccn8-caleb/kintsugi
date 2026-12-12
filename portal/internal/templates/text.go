package templates

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"sort"
	"strings"
	"unicode"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"go.yaml.in/yaml/v3"
)

// Files as text: checking them, rendering them, and adding a block's text at
// the place its placement names without touching the lines around it.
// Design: docs/design/template-builder.md §4.4.

const (
	maxTextBytes     = 256 << 10
	maxFramesPerFile = 200
)

// CheckFile reports structural problems of a file (used when saving).
func CheckFile(f FileSpec) []string {
	if f.Text == nil {
		return nil
	}
	return checkText(f)
}

func checkText(f FileSpec) []string {
	var problems []string
	if len(f.Blocks) > 0 {
		problems = append(problems, "a file has either text or blocks, not both")
	}
	if len(*f.Text) > maxTextBytes {
		problems = append(problems, fmt.Sprintf("the file is larger than %d KiB", maxTextBytes>>10))
	}
	if len(f.Frames) > maxFramesPerFile {
		return append(problems, fmt.Sprintf("too many blocks (%d; max %d)", len(f.Frames), maxFramesPerFile))
	}
	n := len(splitLines(*f.Text))
	for i, a := range f.Frames {
		if a.Start < 0 || a.End <= a.Start || a.End > n {
			problems = append(problems, fmt.Sprintf("the frame of %q covers lines that don't exist", a.Name))
			continue
		}
		for _, b := range f.Frames[:i] {
			apart := a.End <= b.Start || b.End <= a.Start
			nested := (a.Start >= b.Start && a.End <= b.End) || (b.Start >= a.Start && b.End <= a.End)
			if !apart && !nested {
				problems = append(problems, fmt.Sprintf("the frames of %q and %q overlap", b.Name, a.Name))
			}
		}
	}
	return problems
}

// renderTextFile fills in a file's placeholders and checks that the result parses.
func renderTextFile(f FileSpec, values map[string]any) (string, error) {
	text, err := renderText("file", *f.Text, values)
	if err != nil {
		return "", err
	}
	text = strings.TrimRight(text, "\n") + "\n"
	switch f.Format {
	case FormatHCL:
		if _, err := parseHCLWrite(text); err != nil {
			return "", err
		}
		return string(hclwrite.Format([]byte(text))), nil
	case FormatJSON:
		var v any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			var syntax *json.SyntaxError
			if errors.As(err, &syntax) {
				return "", fmt.Errorf("line %d: invalid JSON: %w", 1+strings.Count(text[:syntax.Offset], "\n"), err)
			}
			return "", fmt.Errorf("invalid JSON: %w", err)
		}
		return text, nil
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	for {
		var v any // decoded, not only parsed: that also finds a key given twice
		if err := dec.Decode(&v); errors.Is(err, io.EOF) {
			return text, nil
		} else if err != nil {
			return "", fmt.Errorf("invalid YAML: %s", strings.ReplaceAll(strings.TrimPrefix(err.Error(), "yaml: "), "\n", " "))
		}
	}
}

// errNothingNew: the file has all of the block already.
var errNothingNew = errors.New("the file already has everything this block adds")

// PlaceError says why a block can't be added. Params holds problems with its
// settings, by parameter name.
type PlaceError struct {
	Message string
	Params  map[string]string
	cause   error
}

func (e *PlaceError) Unwrap() error { return e.cause }

func (e *PlaceError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	parts := make([]string, 0, len(e.Params))
	for _, name := range sortedKeys(e.Params) {
		parts = append(parts, name+" "+e.Params[name])
	}
	return strings.Join(parts, "; ")
}

// AddBlock adds a block's text to a file, with its parameters replaced by what
// they're bound to: a fixed value, or a placeholder for a template parameter.
// It returns the file and the indexes of the new frames: one per place the
// block went. Every other line of the file stays as it was.
func AddBlock(f FileSpec, b Block, inst Instance) (FileSpec, []int, error) {
	if !formatsCompatible(f.Format, b.Format) {
		return f, nil, &PlaceError{Message: fmt.Sprintf("%s is %s and the file is %s", b.Name, b.Format, f.Format)}
	}
	body := b.Body
	if inst.Override != nil {
		body = *inst.Override
	}
	fragment, problems, err := bindText(b, body, inst.Bind)
	if len(problems) > 0 {
		return f, nil, &PlaceError{Params: problems}
	}
	if err != nil {
		return f, nil, &PlaceError{Message: err.Error()}
	}
	fragment = strings.Trim(fragment, "\n")

	text := ""
	if f.Text != nil {
		text = *f.Text
	}
	lines := splitLines(text)
	placement := effectivePlacement(b.Placement, inst)
	var places []splice
	if f.Format == FormatHCL {
		places, err = placeHCL(lines, fragment, placement)
	} else {
		places, err = placeYAML(lines, fragment, placement, f.Format)
	}
	if err == nil && len(places) == 0 {
		err = errNothingNew
	}
	if err != nil {
		msg := err.Error()
		if missing := missingRequired(f, b); errors.Is(err, errNoTarget) && missing != "" {
			msg += fmt.Sprintf(" (it goes into what the block %q adds)", missing)
		}
		return f, nil, &PlaceError{Message: msg, cause: err}
	}
	if len(f.Frames)+len(places) > maxFramesPerFile {
		return f, nil, &PlaceError{Message: fmt.Sprintf("a file can hold at most %d blocks", maxFramesPerFile)}
	}

	frame := Frame{Block: b.ID, Slug: b.Slug, Name: b.Name, Version: b.Version}
	out, frames, added := applySplices(lines, f.Frames, places, frame)
	joined := strings.Join(out, "\n") + "\n"
	f.Text, f.Frames, f.Blocks = &joined, frames, nil
	return f, added, nil
}

func missingRequired(f FileSpec, b Block) string {
	for _, slug := range b.Requires {
		found := false
		for _, fr := range f.Frames {
			found = found || fr.Slug == slug
		}
		if !found {
			return slug
		}
	}
	return ""
}

// ToText converts files stored as a list of blocks to text with frames. A
// block that can't be placed is added at the end of its file and reported.
func ToText(c Composition, blocks map[string]Block) (Composition, []Problem) {
	problems := []Problem{}
	out := Composition{Files: make([]FileSpec, 0, len(c.Files))}
	for _, f := range c.Files {
		if f.Text != nil {
			out.Files = append(out.Files, f)
			continue
		}
		empty := ""
		file := FileSpec{Path: f.Path, Format: f.Format, Text: &empty}
		for i, inst := range f.Blocks {
			b, ok := blocks[inst.Block]
			if !ok {
				problems = append(problems, Problem{File: f.Path, Instance: i, Message: fmt.Sprintf("block %q not found", inst.Block)})
				continue
			}
			next, added, err := AddBlock(file, b, inst)
			if err == nil {
				// An override's frame remembers the block's own text, so it shows as edited.
				if inst.Override != nil && len(added) == 1 {
					if own, at, err := AddBlock(file, b, Instance{Block: inst.Block, Bind: inst.Bind, Select: inst.Select, Address: inst.Address}); err == nil && len(at) == 1 {
						next.Frames[added[0]].Original = own.Frames[at[0]].Original
					}
				}
				file = next
				continue
			}
			if errors.Is(err, errNothingNew) {
				continue
			}
			problems = append(problems, Problem{File: f.Path, Instance: i, Block: b.Slug,
				Message: fmt.Sprintf("could not be placed, so its text is at the end of the file: %v", err)})
			body := strings.Split(strings.Trim(b.Body, "\n"), "\n")
			lines := splitLines(*file.Text)
			text, frames, _ := applySplices(lines, file.Frames, []splice{{at: len(lines), anchor: -1, lines: body}},
				Frame{Block: b.ID, Slug: b.Slug, Name: b.Name, Version: b.Version})
			joined := strings.Join(text, "\n") + "\n"
			file.Text, file.Frames = &joined, frames
		}
		out.Files = append(out.Files, file)
	}
	return out, problems
}

// ---- Lines ------------------------------------------------------------------------

// splitLines returns the lines of text, without an empty one for a final newline.
func splitLines(text string) []string {
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// splice inserts lines before line at, after removing del lines there.
type splice struct {
	at, del int
	// anchor is a line of what the lines were added to, -1 for the file
	// itself: frames around that line grow, the others move down.
	anchor int
	before []string // added in front, outside the frame (a blank line)
	lines  []string
}

func applySplices(lines []string, frames []Frame, places []splice, meta Frame) ([]string, []Frame, []int) {
	out := append([]string{}, lines...)
	all := append([]Frame{}, frames...)
	isNew := make([]bool, len(all))
	// From the end, so earlier positions stay right. At the same line, what's
	// indented further belongs to what's above it, so it has to end up first.
	sort.SliceStable(places, func(i, j int) bool {
		if places[i].at != places[j].at {
			return places[i].at > places[j].at
		}
		return indentOf(places[i].lines[0]) < indentOf(places[j].lines[0])
	})
	for _, p := range places {
		added := append(append([]string{}, p.before...), p.lines...)
		delta := len(added) - p.del
		for i := range all {
			f := &all[i]
			inside := p.anchor >= f.Start && p.anchor < f.End
			switch {
			case p.at < f.Start || (p.at == f.Start && !inside):
				f.Start += delta
				f.End += delta
			case p.at < f.End || inside:
				f.End += delta
			}
		}
		out = append(out[:p.at:p.at], append(added, out[p.at+p.del:]...)...)
		f := meta
		f.Start = p.at + len(p.before)
		f.End = f.Start + len(p.lines)
		f.Original = strings.Join(p.lines, "\n")
		all, isNew = append(all, f), append(isNew, true)
	}
	// Outer frames first, then in file order.
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := all[order[i]], all[order[j]]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.End > b.End
	})
	sorted := make([]Frame, len(all))
	var added []int
	for i, from := range order {
		sorted[i] = all[from]
		if isNew[from] {
			added = append(added, i)
		}
	}
	return out, sorted, added
}

func indentLines(lines []string, n int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			l = strings.Repeat(" ", n) + l
		}
		out[i] = l
	}
	return out
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// ---- Placeholders -------------------------------------------------------------------

// shadow returns the lines with every {{% … %}} replaced by a plain word of the
// same length, so a file that isn't YAML or HCL until it's filled in can be
// parsed, with every line where it was. The same placeholder always becomes
// the same word. An action that decides what's included ({{% if … %}}) and is
// alone on its line becomes a comment; control says how it nests (+1, -1).
func shadow(lines []string) (out []string, control []int) {
	control = make([]int, len(lines))
	src := []rune(strings.Join(lines, "\n"))
	line := 0
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			line++
			continue
		}
		if !hasAt(src, i, leftDelim) {
			continue
		}
		end := actionEnd(src, i)
		if end < 0 {
			break // not closed: left as it is, and reported when rendering
		}
		action := string(src[i:end])
		word := strings.TrimLeft(strings.TrimPrefix(action, leftDelim), "- \t")
		depth, isControl := 0, true
		switch firstWord(word) {
		case "if", "range", "with", "define", "block":
			depth = 1
		case "end":
			depth = -1
		case "else":
		default:
			isControl = strings.HasPrefix(word, "/*") || strings.HasPrefix(word, "$")
		}
		control[line] += depth
		fill := filler(action)
		if isControl && aloneOnLine(src, i, end) {
			src[i] = '#'
			fill = fill[1:]
			i++
		}
		for ; i < end; i++ {
			if src[i] == '\n' {
				line++
			} else {
				src[i] = fill[0]
			}
			fill = fill[1:]
		}
		i--
	}
	return strings.Split(string(src), "\n"), control
}

func hasAt(src []rune, i int, s string) bool {
	return i+len(s) <= len(src) && string(src[i:i+len(s)]) == s
}

// actionEnd is the index after the action's closing delimiter, skipping quoted text; -1 if there's none.
func actionEnd(src []rune, start int) int {
	var quote rune
	for i := start + len(leftDelim); i < len(src); i++ {
		switch {
		case quote != 0:
			if src[i] == '\\' && quote == '"' {
				i++
			} else if src[i] == quote {
				quote = 0
			}
		case src[i] == '"' || src[i] == '`':
			quote = src[i]
		case hasAt(src, i, rightDelim):
			return i + len(rightDelim)
		}
	}
	return -1
}

func firstWord(s string) string {
	if i := strings.IndexFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }); i >= 0 {
		return s[:i]
	}
	return s
}

func aloneOnLine(src []rune, start, end int) bool {
	for i := start - 1; i >= 0 && src[i] != '\n'; i-- {
		if src[i] != ' ' && src[i] != '\t' {
			return false
		}
	}
	for i := end; i < len(src) && src[i] != '\n'; i++ {
		if src[i] != ' ' && src[i] != '\t' {
			return false
		}
	}
	return true
}

// filler is a word as long as the action, the same for the same action.
func filler(action string) []rune {
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.Join(strings.Fields(action), "")))
	sum := h.Sum64()
	out := make([]rune, len([]rune(action)))
	for i := range out {
		out[i] = rune('a' + sum%26)
		if sum /= 26; sum == 0 {
			sum = h.Sum64()>>3 + 1
		}
	}
	if len(out) > 0 {
		out[0] = 'K'
	}
	return out
}
