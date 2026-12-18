package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

func TestMain(m *testing.M) {
	if os.Getenv("GOWX_TEST_PROVIDER") == "1" {
		os.Exit(runFakeProvider())
	}
	os.Exit(m.Run())
}

func runFakeProvider() int {
	mode := os.Getenv("GOWX_FAKE_MODE")
	switch mode {
	case "ok":
		_ = forecast.WriteJSON(os.Stdout, forecast.Report{
			Location: "Sac City, IA",
			Lat:      "42.4171",
			Lon:      "-94.9960",
			Mode:     "daily",
			Periods: []forecast.Period{{
				Name: "Today", Temperature: 64, TemperatureUnit: "F",
				WindSpeed: "2 to 10 mph", WindDirection: "SW",
				ShortForecast: "Sunny", DetailedForecast: "Sunny. High near 64.",
				IsDaytime: true,
			}},
			Alerts: []forecast.Alert{},
		})
		return 0
	case "hourly":
		_ = forecast.WriteJSON(os.Stdout, forecast.Report{
			Location: "Sac City, IA", Lat: "42.4171", Lon: "-94.9960", Mode: "hourly",
			Periods: []forecast.Period{{StartTime: "2026-11-19T14:00:00-06:00", Temperature: 63, TemperatureUnit: "F", WindSpeed: "5 mph", WindDirection: "SW", ShortForecast: "Sunny", IsDaytime: true}},
			Alerts:  []forecast.Alert{},
		})
		return 0
	case "error":
		forecast.WriteJSONError(os.Stdout, forecast.OpErr(forecast.ErrInvalidZIP, "", "abcde", `ZIP must be 5 digits (or ZIP+4), got "abcde"`, nil))
		return 1
	case "stderr":
		os.Stderr.WriteString("provider exploded\n")
		return 1
	case "badjson":
		os.Stdout.WriteString("not-json")
		return 0
	case "sleep":
		time.Sleep(2 * time.Second)
		return 0
	case "echoargs":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"location": strings.Join(os.Args[1:], " "),
			"lat":      "0.0000",
			"lon":      "0.0000",
			"mode":     "daily",
			"periods":  []any{},
			"alerts":   []any{},
		})
		return 0
	default:
		os.Stderr.WriteString("unknown fake mode\n")
		return 2
	}
}

func TestValidCountryCode(t *testing.T) {
	ok := []string{"us", "de", "gb", "jp"}
	for _, cc := range ok {
		if !ValidCountryCode(cc) {
			t.Errorf("ValidCountryCode(%q) = false", cc)
		}
	}
	bad := []string{"", "u", "usa", "US", "Us", "u1", "u-", "../", "us/", "u s", "12"}
	for _, cc := range bad {
		if ValidCountryCode(cc) {
			t.Errorf("ValidCountryCode(%q) = true", cc)
		}
	}
}

func TestScanProvidersIgnoresWxConfig(t *testing.T) {
	dir := t.TempDir()
	writeExec(t, dir, "wx-us")
	writeExec(t, dir, "wx-de")
	writeExec(t, dir, "wx-config")
	writeExec(t, dir, "wx-USA")
	writeExec(t, dir, "wx-u")
	writeExec(t, dir, "wx-usa")
	if runtime.GOOS != "windows" {
		writeFile(t, dir, "wx-fr", 0o644) // not executable on Unix
	}
	if err := os.Mkdir(filepath.Join(dir, hostProviderName("wx-gb")), 0o755); err != nil {
		t.Fatal(err)
	}

	got := ScanProviders(dir)
	if len(got) != 2 {
		t.Fatalf("got %#v, want wx-de and wx-us", got)
	}
	if got[0].Name != "wx-de" || got[1].Name != "wx-us" {
		t.Fatalf("sorted names = %s, %s", got[0].Name, got[1].Name)
	}
	for _, p := range got {
		if p.Name == "wx-config" {
			t.Fatal("wx-config should be ignored")
		}
	}
}

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		country string
		zip     string
		query   string
		city    string
		state   string
		hourly  bool
		json    bool
		list    bool
		err     string
	}{
		{name: "country zip hourly", args: []string{"-country", "us", "51501", "-hourly"}, country: "us", query: "51501", hourly: true},
		{name: "hourly then zip", args: []string{"-hourly", "-country", "us", "51501"}, country: "us", query: "51501", hourly: true},
		{name: "zip flag", args: []string{"-country", "us", "-zip", "51501"}, country: "us", zip: "51501"},
		{name: "two positionals", args: []string{"-country", "us", "51501", "50583"}, country: "us", err: "too many arguments"},
		{name: "zip flag and positional", args: []string{"-country", "us", "-zip", "51501", "50583"}, country: "us", err: "pass the ZIP with -zip or as an argument, not both"},
		{name: "terminator flag-like", args: []string{"-country", "us", "--", "-hourly"}, country: "us", query: "-hourly"},
		{name: "city state forwarded without US validation", args: []string{"-country", "us", "-city", "Sac City", "-state", "Iowa"}, country: "us", city: "Sac City", state: "Iowa"},
		{name: "city without state is forwarded", args: []string{"-country", "de", "-city", "Berlin"}, country: "de", city: "Berlin"},
		{name: "list", args: []string{"-list"}, list: true},
		{name: "list json", args: []string{"-list", "-json"}, list: true, json: true},
		{name: "flags after location", args: []string{"50583", "-json", "-country", "us"}, country: "us", query: "50583", json: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := parseArgs(tc.args)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Fatalf("error = %v; want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs() error = %v", err)
			}
			if cfg.country != tc.country || cfg.zip != tc.zip || cfg.query != tc.query || cfg.city != tc.city || cfg.state != tc.state || cfg.hourly != tc.hourly || cfg.json != tc.json || cfg.list != tc.list {
				t.Fatalf("got %+v", cfg)
			}
		})
	}
}

func TestMissingCountryListsProviders(t *testing.T) {
	dir := t.TempDir()
	writeExec(t, dir, "wx-us")
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"50583"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
	if code != 1 {
		t.Fatalf("exit = %d", code)
	}
	msg := stderr.String()
	if !strings.Contains(msg, "missing required flag -country") {
		t.Fatalf("stderr = %q", msg)
	}
	if !strings.Contains(msg, "wx-us") {
		t.Fatalf("missing installed provider in error: %q", msg)
	}
}

func TestInvalidCountry(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-country", "US", "50583"}, strings.NewReader(""), &stdout, &stderr, nil, t.TempDir())
	if code != 1 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(stderr.String(), `invalid country code "US"`) {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestMissingProviderBinary(t *testing.T) {
	dir := t.TempDir()
	writeExec(t, dir, "wx-us")
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-country", "de", "10115"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
	if code != 1 {
		t.Fatalf("exit = %d", code)
	}
	msg := stderr.String()
	if !strings.Contains(msg, `provider binary "wx-de" not found`) {
		t.Fatalf("stderr = %q", msg)
	}
	if !strings.Contains(msg, "wx-us") {
		t.Fatalf("should list installed providers: %q", msg)
	}
}

func TestListPrettyAndJSON(t *testing.T) {
	dir := t.TempDir()
	writeExec(t, dir, "wx-us")
	writeExec(t, dir, "wx-config")

	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"-list"}, strings.NewReader(""), &stdout, &stderr, nil, dir); code != 0 {
		t.Fatalf("exit = %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "wx-us") || strings.Contains(stdout.String(), "wx-config") {
		t.Fatalf("list = %q", stdout.String())
	}

	stdout.Reset()
	if code := runCLI([]string{"-list", "-json"}, strings.NewReader(""), &stdout, &stderr, nil, dir); code != 0 {
		t.Fatalf("json exit = %d", code)
	}
	var body struct {
		Providers []InstalledProvider `json:"providers"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Providers) != 1 || body.Providers[0].Code != "us" {
		t.Fatalf("providers = %+v", body.Providers)
	}
}

func TestStubProviderPrettyAndJSON(t *testing.T) {
	rep := forecast.Report{
		Location: "Sac City, IA", Lat: "42.4171", Lon: "-94.9960", Mode: "daily",
		Periods: []forecast.Period{
			{Name: "Today", IsDaytime: true, Temperature: 64, TemperatureUnit: "F", WindSpeed: "2 to 10 mph", WindDirection: "SW", ShortForecast: "Sunny", DetailedForecast: "Sunny. High near 64."},
			{Name: "Tonight", IsDaytime: false, Temperature: 44, TemperatureUnit: "F", ShortForecast: "Mostly Cloudy"},
		},
	}
	stub := &stubProvider{rep: rep}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-country", "us", "50583"}, strings.NewReader(""), &stdout, &stderr, stub, "")
	if code != 0 {
		t.Fatalf("exit = %d stderr %s", code, stderr.String())
	}
	if stub.got.Query != "50583" {
		t.Fatalf("forwarded query = %q", stub.got.Query)
	}
	if !strings.Contains(stdout.String(), "Sac City, IA (42.4171, -94.9960)") {
		t.Fatalf("pretty output:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "TODAY") {
		t.Fatalf("missing TODAY:\n%s", stdout.String())
	}

	stdout.Reset()
	code = runCLI([]string{"-country", "us", "-json", "50583"}, strings.NewReader(""), &stdout, &stderr, stub, "")
	if code != 0 {
		t.Fatalf("json exit = %d", code)
	}
	var got forecast.Report
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Location != "Sac City, IA" || got.Mode != "daily" {
		t.Fatalf("json report = %+v", got)
	}
}

func TestStubProviderJSONErrorPassthrough(t *testing.T) {
	stub := &stubProvider{err: &forecast.RemoteError{Info: forecast.ErrorInfo{
		Code: forecast.CodeInvalidZIP, Message: `ZIP must be 5 digits (or ZIP+4), got "abcde"`,
		Hint: "Ask for a 5-digit US ZIP code.", Input: "abcde",
	}}}
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-country", "us", "-json", "abcde"}, strings.NewReader(""), &stdout, &stderr, stub, "")
	if code != 1 {
		t.Fatalf("exit = %d", code)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}
	var env forecast.Envelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != forecast.CodeInvalidZIP || env.Error.Input != "abcde" {
		t.Fatalf("error = %+v", env.Error)
	}
}

func TestJSONMissingCountry(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-json", "50583"}, strings.NewReader(""), &stdout, &stderr, nil, t.TempDir())
	if code != 1 {
		t.Fatalf("exit = %d", code)
	}
	var env forecast.Envelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	if env.Error.Code != forecast.CodeMissingCountry {
		t.Fatalf("code = %s", env.Error.Code)
	}
}

func TestExecProviderSuccessAndErrors(t *testing.T) {
	helper := func(mode string, timeout time.Duration) *ExecProvider {
		return helperProvider(t, mode, timeout)
	}

	t.Run("success", func(t *testing.T) {
		p := helper("ok", 0)
		rep, err := p.Fetch(context.Background(), Request{Query: "50583"})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Location != "Sac City, IA" || len(rep.Periods) != 1 {
			t.Fatalf("rep = %+v", rep)
		}
	})
	t.Run("json error", func(t *testing.T) {
		p := helper("error", 0)
		_, err := p.Fetch(context.Background(), Request{Query: "abcde"})
		var re *forecast.RemoteError
		if !errors.As(err, &re) || re.Info.Code != forecast.CodeInvalidZIP {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("stderr error", func(t *testing.T) {
		p := helper("stderr", 0)
		_, err := p.Fetch(context.Background(), Request{Query: "50583"})
		if err == nil || !strings.Contains(err.Error(), "provider exploded") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("bad json", func(t *testing.T) {
		p := helper("badjson", 0)
		_, err := p.Fetch(context.Background(), Request{Query: "50583"})
		if err == nil || !strings.Contains(err.Error(), "invalid JSON") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		p := helper("sleep", 50*time.Millisecond)
		_, err := p.Fetch(context.Background(), Request{Query: "50583"})
		if err == nil {
			t.Fatal("expected timeout")
		}
		info := forecast.Classify(err)
		if info.Code != forecast.CodeTimeout {
			t.Fatalf("code = %s err = %v", info.Code, err)
		}
	})
	t.Run("forwards args", func(t *testing.T) {
		p := helper("echoargs", 0)
		rep, err := p.Fetch(context.Background(), Request{ZIP: "50583", Hourly: true, City: "", State: ""})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rep.Location, "-json") || !strings.Contains(rep.Location, "-hourly") || !strings.Contains(rep.Location, "-zip 50583") {
			t.Fatalf("args recorded in location = %q", rep.Location)
		}
	})
}

func TestScanProvidersWindows(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "wx-us.exe", 0o644)
	writeFile(t, dir, "WX-DE.CMD", 0o644)
	writeFile(t, dir, "wx-config.exe", 0o644)
	writeFile(t, dir, "wx-us.txt", 0o644)
	writeFile(t, dir, "wx-fr", 0o644)
	writeFile(t, dir, "wx-USA.exe", 0o644)
	if err := os.Mkdir(filepath.Join(dir, "wx-gb.exe"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := scanProviders(dir, "windows", "")
	if len(got) != 2 {
		t.Fatalf("got %#v, want wx-de and wx-us", got)
	}
	if got[0].Name != "wx-de" || got[0].Code != "de" {
		t.Fatalf("first = %+v, want code de name wx-de", got[0])
	}
	if got[1].Name != "wx-us" || got[1].Code != "us" {
		t.Fatalf("second = %+v, want code us name wx-us", got[1])
	}
	if got[0].Path != filepath.Join(dir, "WX-DE.CMD") {
		t.Fatalf("wx-de path = %q", got[0].Path)
	}
	if got[1].Path != filepath.Join(dir, "wx-us.exe") {
		t.Fatalf("wx-us path = %q", got[1].Path)
	}
}

func TestScanProvidersWindowsDedupPATH(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	writeFile(t, first, "wx-us.exe", 0o644)
	writeFile(t, second, "WX-US.CMD", 0o644)
	writeFile(t, second, "wx-de.exe", 0o644)

	pathEnv := first + string(os.PathListSeparator) + second
	got := scanProviders(pathEnv, "windows", "")
	if len(got) != 2 {
		t.Fatalf("got %#v, want wx-de and wx-us", got)
	}
	if got[0].Name != "wx-de" || got[1].Name != "wx-us" {
		t.Fatalf("sorted names = %s, %s", got[0].Name, got[1].Name)
	}
	if got[1].Path != filepath.Join(first, "wx-us.exe") {
		t.Fatalf("first PATH match should win, got %q", got[1].Path)
	}
}

func TestScanProvidersWindowsPATHEXT(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "wx-us.exe", 0o644)
	writeFile(t, dir, "wx-de.cmd", 0o644)

	got := scanProviders(dir, "windows", ".EXE")
	if len(got) != 1 || got[0].Name != "wx-us" {
		t.Fatalf("PATHEXT=.EXE got %#v, want only wx-us", got)
	}

	got = scanProviders(dir, "windows", "exe;cmd")
	if len(got) != 2 {
		t.Fatalf("PATHEXT without dots got %#v, want wx-de and wx-us", got)
	}
}

func TestScanProvidersUnixIgnoresWindowsExt(t *testing.T) {
	dir := t.TempDir()
	writeExec(t, dir, "wx-us.exe")
	got := scanProviders(dir, "linux", "")
	if len(got) != 0 {
		t.Fatalf("unix scan should ignore wx-us.exe, got %#v", got)
	}
}

func TestLookPathWindowsExt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "wx-us.exe", 0o644)
	writeFile(t, dir, "WX-DE.CMD", 0o644)
	writeFile(t, dir, "wx-fr.txt", 0o644)

	got, err := lookPathIn("wx-us", dir, "windows", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "wx-us.exe") {
		t.Fatalf("lookPathIn(wx-us) = %q", got)
	}

	got, err = lookPathIn("wx-de", dir, "windows", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "WX-DE.CMD") {
		t.Fatalf("lookPathIn(wx-de) = %q", got)
	}

	if _, err := lookPathIn("wx-fr", dir, "windows", ""); err == nil {
		t.Fatal("wx-fr.txt should not match PATHEXT")
	}
}

func TestLookPathWindowsPrefersPATHEXTOrder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "wx-us.cmd", 0o644)
	writeFile(t, dir, "wx-us.exe", 0o644)

	got, err := lookPathIn("wx-us", dir, "windows", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "wx-us.exe") {
		t.Fatalf("LookPath PATHEXT order should prefer .exe over .cmd, got %q", got)
	}
}

func TestEndToEndFakeProviderBinary(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, hostProviderName("wx-us"))
	buildSelfAs(t, bin)

	t.Setenv("GOWX_TEST_PROVIDER", "1")
	t.Setenv("GOWX_FAKE_MODE", "ok")

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-country", "us", "50583"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
	if code != 0 {
		t.Fatalf("exit = %d\nstdout %s\nstderr %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "Sac City, IA") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func helperProvider(t *testing.T, mode string, timeout time.Duration) *ExecProvider {
	t.Helper()
	return &ExecProvider{
		Path:    os.Args[0],
		Name:    "wx-us",
		Timeout: timeout,
		Command: func(ctx context.Context, name string, args ...string) *exec.Cmd {
			cmdArgs := append([]string{"-test.run=TestHelperNeverRuns", "--"}, args...)
			cmd := exec.CommandContext(ctx, os.Args[0], cmdArgs...)
			cmd.Env = append(os.Environ(), "GOWX_TEST_PROVIDER=1", "GOWX_FAKE_MODE="+mode)
			return cmd
		},
	}
}

func buildSelfAs(t *testing.T, dest string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func hostProviderName(name string) string {
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		return name + ".exe"
	}
	return name
}

func writeExec(t *testing.T, dir, name string) {
	t.Helper()
	writeFile(t, dir, hostProviderName(name), 0o755)
}

func writeFile(t *testing.T, dir, name string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
}

func TestHelperNeverRuns(t *testing.T) {}
