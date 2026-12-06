package main

import (
	"bytes"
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
		city   string
		state  string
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
		{
			name:  "city and state",
			args:  []string{"-city", "Sac City", "-state", "IA"},
			city:  "Sac City",
			state: "IA",
		},
		{
			name:  "lowercase state and json",
			args:  []string{"-json", "-city", "Sac City", "-state", "ia"},
			city:  "Sac City",
			state: "IA",
			json:  true,
		},
		{
			name:   "state then city then hourly",
			args:   []string{"-state", "mo", "-hourly", "-city", "Springfield"},
			city:   "Springfield",
			state:  "MO",
			hourly: true,
		},
		{
			name:  "dc",
			args:  []string{"-city", "Washington", "-state", "dc"},
			city:  "Washington",
			state: "DC",
		},
		{
			name:  "trimmed city and state",
			args:  []string{"-city", "  Nome  ", "-state", " ak "},
			city:  "Nome",
			state: "AK",
		},
		{
			name:  "equals form",
			args:  []string{"--city=Springfield", "--state=mo", "--json"},
			city:  "Springfield",
			state: "MO",
			json:  true,
		},
		{
			name: "city without state",
			args: []string{"-city", "Sac City"},
			err:  "pass -city and -state together",
		},
		{
			name: "state without city",
			args: []string{"-state", "IA"},
			err:  "pass -city and -state together",
		},
		{
			name: "json after city without state",
			args: []string{"-city", "Sac City", "-json"},
			json: true,
			err:  "pass -city and -state together",
		},
		{
			name: "json before state without city",
			args: []string{"-json", "-state", "IA"},
			json: true,
			err:  "pass -city and -state together",
		},
		{
			name: "city state and positional zip",
			args: []string{"-city", "Sac City", "-state", "IA", "50583"},
			err:  "pass a ZIP or -city and -state, not both",
		},
		{
			name: "json after city state and positional zip",
			args: []string{"-city", "Sac City", "-state", "IA", "50583", "-json"},
			json: true,
			err:  "pass a ZIP or -city and -state, not both",
		},
		{
			name: "city state and zip flag",
			args: []string{"-zip", "50583", "-city", "Sac City", "-state", "IA"},
			err:  "pass a ZIP or -city and -state, not both",
		},
		{
			name: "invalid state name",
			args: []string{"-city", "Sac City", "-state", "Iowa"},
			err:  `state must be a 2-letter US state or DC, got "Iowa"`,
		},
		{
			name: "invalid state code",
			args: []string{"-city", "Nome", "-state", "XX", "-json"},
			json: true,
			err:  `state must be a 2-letter US state or DC, got "XX"`,
		},
		{
			name: "territory is not a state",
			args: []string{"-city", "San Juan", "-state", "PR"},
			err:  `state must be a 2-letter US state or DC, got "PR"`,
		},
		{
			name: "blank city counts as missing",
			args: []string{"-city", "   ", "-state", "IA"},
			err:  "pass -city and -state together",
		},
		{
			name:  "city value that looks like a flag",
			args:  []string{"-city", "-json", "-state", "IA"},
			city:  "-json",
			state: "IA",
		},
		{
			name:  "double dash as a city value is not the terminator",
			args:  []string{"-city", "--", "-state", "IA"},
			city:  "--",
			state: "IA",
		},
		{
			name: "terminator then city flags are positionals",
			args: []string{"-city", "Sac City", "--", "-state", "IA"},
			err:  "too many arguments",
		},
		{
			name: "city state terminator and a zip",
			args: []string{"-city", "Sac City", "-state", "IA", "--", "50583"},
			err:  "pass a ZIP or -city and -state, not both",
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
			if cfg.zip != tc.zip || cfg.city != tc.city || cfg.state != tc.state || cfg.hourly != tc.hourly || cfg.json != tc.json {
				t.Fatalf("got zip=%q city=%q state=%q hourly=%v json=%v; want zip=%q city=%q state=%q hourly=%v json=%v",
					cfg.zip, cfg.city, cfg.state, cfg.hourly, cfg.json, tc.zip, tc.city, tc.state, tc.hourly, tc.json)
			}
		})
	}
}

func TestUSStateCodes(t *testing.T) {
	if len(usStateCodes) != 51 {
		t.Fatalf("len = %d, want 51 (50 states + DC)", len(usStateCodes))
	}
	for code := range usStateCodes {
		cfg, err := parseArgs([]string{"-city", "X", "-state", strings.ToLower(code)})
		if err != nil || cfg.state != code || cfg.city != "X" {
			t.Errorf("%s: state=%q city=%q err=%v", code, cfg.state, cfg.city, err)
		}
	}
}

func TestTextModePlaceError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-city", "Sac City"}, strings.NewReader(""), &stdout, &stderr, nil)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if stderr.String() != "gowx: pass -city and -state together\n" {
		t.Fatalf("stderr = %q", stderr.String())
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
