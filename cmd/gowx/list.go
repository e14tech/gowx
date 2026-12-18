package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
// On Windows, names such as wx-us.exe are accepted when the extension is in
// PATHEXT, and Code/Name are normalized to us / wx-us.
func ScanProviders(pathEnv string) []InstalledProvider {
	return scanProviders(pathEnv, runtime.GOOS, os.Getenv("PATHEXT"))
}

// scanProviders is ScanProviders with an explicit GOOS and PATHEXT so Windows
// matching can be tested on Unix.
func scanProviders(pathEnv, goos, pathext string) []InstalledProvider {
	if pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	windows := goos == "windows"
	var exts []string
	if windows {
		exts = windowsPathExts(pathext)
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
			code, name, ok := providerName(e.Name(), windows, exts)
			if !ok {
				continue
			}
			if _, dup := seen[name]; dup {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if !isExecutable(full, e, windows) {
				continue
			}
			seen[name] = struct{}{}
			out = append(out, InstalledProvider{Code: code, Name: name, Path: full})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func providerName(filename string, windows bool, exts []string) (code, name string, ok bool) {
	if windows {
		base, matched := stripWindowsExt(filename, exts)
		if !matched {
			return "", "", false
		}
		lower := strings.ToLower(base)
		if !strings.HasPrefix(lower, "wx-") {
			return "", "", false
		}
		code = lower[len("wx-"):]
		if !ValidCountryCode(code) {
			return "", "", false
		}
		return code, "wx-" + code, true
	}
	code, ok = providerCode(filename)
	if !ok {
		return "", "", false
	}
	return code, filename, true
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

func stripWindowsExt(filename string, exts []string) (string, bool) {
	lower := strings.ToLower(filename)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) && len(filename) > len(ext) {
			return filename[:len(filename)-len(ext)], true
		}
	}
	return "", false
}

// windowsPathExts parses PATHEXT the same way exec.LookPath does.
// An unset or empty PATHEXT defaults to .com, .exe, .bat, and .cmd.
func windowsPathExts(pathext string) []string {
	if pathext == "" {
		return []string{".com", ".exe", ".bat", ".cmd"}
	}
	var exts []string
	for _, e := range strings.Split(pathext, ";") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if e[0] != '.' {
			e = "." + e
		}
		exts = append(exts, e)
	}
	if len(exts) == 0 {
		return []string{".com", ".exe", ".bat", ".cmd"}
	}
	return exts
}

func isExecutable(path string, e os.DirEntry, windows bool) bool {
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
	if windows {
		// A regular file whose extension is in PATHEXT is treated as executable.
		return true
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
