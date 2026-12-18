package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// InstalledProvider is one wx-<cc> binary found on PATH.
type InstalledProvider struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// ValidCountryCode reports whether cc is exactly two lowercase ASCII letters.
// That restriction keeps -country from becoming a path or an arbitrary binary.
func ValidCountryCode(cc string) bool {
	if len(cc) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		c := cc[i]
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

func providerBinary(cc string) string {
	return "wx-" + cc
}

// ScanProviders walks PATH and returns executable files named wx- followed
// by exactly two lowercase ASCII letters. Tools such as wx-config are ignored.
// The first match for a name wins, the same rule exec.LookPath uses.
func ScanProviders(pathEnv string) []InstalledProvider {
	if pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	seen := map[string]struct{}{}
	var out []InstalledProvider
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			dir = "."
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			code, ok := providerCode(name)
			if !ok {
				continue
			}
			if _, dup := seen[name]; dup {
				continue
			}
			full := filepath.Join(dir, name)
			if !isExecutable(full, e) {
				continue
			}
			seen[name] = struct{}{}
			out = append(out, InstalledProvider{Code: code, Name: name, Path: full})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func providerCode(name string) (string, bool) {
	if !strings.HasPrefix(name, "wx-") {
		return "", false
	}
	code := strings.TrimPrefix(name, "wx-")
	if !ValidCountryCode(code) {
		return "", false
	}
	return code, true
}

func isExecutable(path string, e os.DirEntry) bool {
	info, err := e.Info()
	if err != nil {
		info, err = os.Stat(path)
		if err != nil {
			return false
		}
	}
	if info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}

func formatInstalled(providers []InstalledProvider) string {
	if len(providers) == 0 {
		return "No wx-<cc> providers found on PATH."
	}
	var b strings.Builder
	b.WriteString("Installed providers on PATH:")
	for _, p := range providers {
		fmt.Fprintf(&b, "\n  %s  %s", p.Name, p.Path)
	}
	return b.String()
}
