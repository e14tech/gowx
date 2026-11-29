package main

import (
	"strings"
	"testing"
)

func TestNormalizeZIP(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{in: "50583", want: "50583", ok: true},
		{in: "  50583 ", want: "50583", ok: true},
		{in: "50583-1234", want: "50583", ok: true},
		{in: "5058", ok: false},
		{in: "505830", ok: false},
		{in: "abcde", ok: false},
		{in: "", ok: false},
		{in: "50583-abcd", ok: false},
	}
	for _, tc := range tests {
		got, err := normalizeZIP(tc.in)
		if tc.ok {
			if err != nil || got != tc.want {
				t.Errorf("normalizeZIP(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("normalizeZIP(%q) = %q, want an error", tc.in, got)
		}
	}
}

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		zip    string
		hourly bool
		json   bool
		err    string
	}{
		{
			name:   "zip then hourly",
			args:   []string{"51501", "-hourly"},
			zip:    "51501",
			hourly: true,
		},
		{
			name:   "hourly then zip",
			args:   []string{"-hourly", "51501"},
			zip:    "51501",
			hourly: true,
		},
		{
			name:   "zip flag and hourly",
			args:   []string{"-zip", "51501", "-hourly"},
			zip:    "51501",
			hourly: true,
		},
		{
			name: "two positional zips",
			args: []string{"51501", "50583"},
			err:  "too many arguments",
		},
		{
			name: "zip flag and positional zip",
			args: []string{"-zip", "51501", "50583"},
			err:  "pass the ZIP with -zip or as an argument, not both",
		},
		{
			name: "no arguments",
		},
		{
			name:   "hourly only",
			args:   []string{"-hourly"},
			hourly: true,
		},
		{
			name: "bool flag with an explicit value after the zip",
			args: []string{"51501", "-hourly=false"},
			zip:  "51501",
		},
		{
			name:   "terminator then a flag-like argument",
			args:   []string{"--", "-hourly"},
			zip:    "-hourly",
			hourly: false,
		},
		{
			name:   "flag, terminator, then zip",
			args:   []string{"-hourly", "--", "51501"},
			zip:    "51501",
			hourly: true,
		},
		{
			name: "zip, terminator, then a flag",
			args: []string{"51501", "--", "-hourly"},
			err:  "too many arguments",
		},
		{
			name: "double dash as a zip value is not the terminator",
			args: []string{"-zip", "--", "51501"},
			err:  "pass the ZIP with -zip or as an argument, not both",
		},
		{
			name:   "equals form and long flag names",
			args:   []string{"--zip=51501", "--hourly"},
			zip:    "51501",
			hourly: true,
		},
		{
			name: "zip then json",
			args: []string{"51501", "-json"},
			zip:  "51501",
			json: true,
		},
		{
			name: "json then zip",
			args: []string{"-json", "51501"},
			zip:  "51501",
			json: true,
		},
		{
			name:   "json and hourly after the zip",
			args:   []string{"51501", "-hourly", "-json"},
			zip:    "51501",
			hourly: true,
			json:   true,
		},
		{
			name: "json only",
			args: []string{"-json"},
			json: true,
		},
		{
			name: "json with two zips",
			args: []string{"-json", "51501", "50583"},
			json: true,
			err:  "too many arguments",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := parseArgs(tc.args)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Fatalf("error = %v; want %q", err, tc.err)
				}
				if cfg.json != tc.json {
					t.Fatalf("json = %v; want %v", cfg.json, tc.json)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs() error = %v", err)
			}
			if cfg.zip != tc.zip || cfg.hourly != tc.hourly || cfg.json != tc.json {
				t.Fatalf("got zip=%q hourly=%v json=%v; want zip=%q hourly=%v json=%v",
					cfg.zip, cfg.hourly, cfg.json, tc.zip, tc.hourly, tc.json)
			}
		})
	}
}

func TestReadZIP(t *testing.T) {
	got, err := readZIP(strings.NewReader("  50583 \n"))
	if err != nil || got != "50583" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := readZIP(strings.NewReader("")); err == nil {
		t.Fatal("expected an error on empty input")
	}
}
