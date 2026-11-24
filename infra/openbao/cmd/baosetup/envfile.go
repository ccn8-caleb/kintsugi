package main

import (
	"os"
	"sort"
	"strings"
)

// setEnvFile sets KEY=value lines in an env file: existing assignments
// (commented-out ones too) are replaced in place, missing ones appended.
// The file's mode is kept; a new file is created 0600.
func setEnvFile(path string, values map[string]string) error {
	mode := os.FileMode(0o600)
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	out := updateEnv(string(raw), values)
	return os.WriteFile(path, []byte(out), mode)
}

func updateEnv(text string, values map[string]string) string {
	done := map[string]bool{}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	for i, line := range lines {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#"))
		name, _, ok := strings.Cut(t, "=")
		name = strings.TrimSpace(name)
		if v, want := values[name]; ok && want && !done[name] {
			lines[i] = name + "=" + v
			done[name] = true
		}
	}
	var missing []string
	for k := range values {
		if !done[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		lines = append(lines, "", "# Development OpenBao (infra/openbao, set by baosetup)")
		for _, k := range missing {
			lines = append(lines, k+"="+values[k])
		}
	}
	return strings.Join(lines, "\n") + "\n"
}
