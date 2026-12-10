package audit

import (
	_ "embed"
	"strings"
	"sync"
)

//go:generate go run ./gentaggable

// tagTypesFile lists, for every resource type of the providers the scanner
// knows, the argument holding its tags, or "-" when it takes none. It's
// generated from the providers' own schemas (gentaggable), not kept by hand.
//
//go:embed tagtypes.txt
var tagTypesFile string

var tagTypes = sync.OnceValue(func() map[string]string {
	types := map[string]string{}
	for _, line := range strings.Split(tagTypesFile, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if typ, attr, ok := strings.Cut(line, " "); ok {
			types[typ] = attr
		}
	}
	return types
})

// tagSupport says whether a resource type takes tags and in which argument.
// Types the generated list doesn't know (another provider, or a type newer
// than the list) are assumed to take tags, so they're still checked.
func tagSupport(resourceType string) (attr string, taggable bool) {
	switch attr := tagTypes()[resourceType]; attr {
	case "-":
		return "", false
	case "":
		return tagAttribute(resourceType), true
	default:
		return attr, true
	}
}
