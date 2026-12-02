package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScanDirs(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"infra", "testenv/aws"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	good := []struct {
		list      string
		mustExist bool
		want      []string
	}{
		{defaultTerraformDirs, false, []string{"infra", "terraform"}}, // defaults: terraform/ may be missing
		{" testenv , ./testenv/aws/ ,", true, []string{"testenv", "testenv/aws"}},
		{".", true, []string{"."}},
	}
	for _, c := range good {
		got, err := scanDirs(root, c.list, c.mustExist)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("scanDirs(%q, %v) = %q, %v; want %q", c.list, c.mustExist, got, err, c.want)
		}
	}

	bad := []struct {
		list      string
		mustExist bool
	}{
		{"terraform", true},              // named on the command line but missing
		{"testenv/aws/main.tf", true},    // not a directory
		{"../elsewhere", false},          // leaves the repository
		{"infra/../../elsewhere", false}, // leaves it after cleaning
		{filepath.Join(root, "infra"), false},
		{" , ", false}, // nothing given
	}
	for _, c := range bad {
		if got, err := scanDirs(root, c.list, c.mustExist); err == nil {
			t.Errorf("scanDirs(%q, %v) = %q, want an error", c.list, c.mustExist, got)
		}
	}
}
