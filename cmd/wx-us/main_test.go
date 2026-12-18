package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/e14tech/gowx/v2/internal/forecast"
	"github.com/e14tech/gowx/v2/internal/nws"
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
		{name: "zip then hourly", args: []string{"51501", "-hourly"}, zip: "51501", hourly: true},
		{name: "hourly then zip", args: []string{"-hourly", "51501"}, zip: "51501", hourly: true},
		{name: "zip flag and hourly", args: []string{"-zip", "51501", "-hourly"}, zip: "51501", hourly: true},
		{name: "two positional zips", args: []string{"51501", "50583"}, err: "too many arguments"},
		{name: "zip flag and positional zip", args: []string{"-zip", "51501", "50583"}, err: "pass the ZIP with -zip or as an argument, not both"},
		{name: "no arguments"},
		{name: "hourly only", args: []string{"-hourly"}, hourly: true},
		{name: "bool flag with an explicit value after the zip", args: []string{"51501", "-hourly=false"}, zip: "51501"},
		{name: "terminator then a flag-like argument", args: []string{"--", "-hourly"}, zip: "-hourly"},
		{name: "flag, terminator, then zip", args: []string{"-hourly", "--", "51501"}, zip: "51501", hourly: true},
		{name: "zip, terminator, then a flag", args: []string{"51501", "--", "-hourly"}, err: "too many arguments"},
		{name: "double dash as a zip value is not the terminator", args: []string{"-zip", "--", "51501"}, err: "pass the ZIP with -zip or as an argument, not both"},
		{name: "equals form and long flag names", args: []string{"--zip=51501", "--hourly"}, zip: "51501", hourly: true},
		{name: "zip then json", args: []string{"51501", "-json"}, zip: "51501", json: true},
		{name: "json then zip", args: []string{"-json", "51501"}, zip: "51501", json: true},
		{name: "city and state", args: []string{"-city", "Sac City", "-state", "IA"}, city: "Sac City", state: "IA"},
		{name: "lowercase state and json", args: []string{"-json", "-city", "Sac City", "-state", "ia"}, city: "Sac City", state: "IA", json: true},
		{name: "state then city then hourly", args: []string{"-state", "mo", "-hourly", "-city", "Springfield"}, city: "Springfield", state: "MO", hourly: true},
		{name: "dc", args: []string{"-city", "Washington", "-state", "dc"}, city: "Washington", state: "DC"},
		{name: "trimmed city and state", args: []string{"-city", "  Nome  ", "-state", " ak "}, city: "Nome", state: "AK"},
		{name: "city without state", args: []string{"-city", "Sac City"}, err: "pass -city and -state together"},
		{name: "state without city", args: []string{"-state", "IA"}, err: "pass -city and -state together"},
		{name: "city state and positional zip", args: []string{"-city", "Sac City", "-state", "IA", "50583"}, err: "pass a ZIP or -city and -state, not both"},
		{name: "invalid state name", args: []string{"-city", "Sac City", "-state", "Iowa"}, err: `state must be a 2-letter US state or DC, got "Iowa"`},
		{name: "invalid state code", args: []string{"-city", "Nome", "-state", "XX", "-json"}, json: true, err: `state must be a 2-letter US state or DC, got "XX"`},
		{name: "territory is not a state", args: []string{"-city", "San Juan", "-state", "PR"}, err: `state must be a 2-letter US state or DC, got "PR"`},
		{name: "blank city counts as missing", args: []string{"-city", "   ", "-state", "IA"}, err: "pass -city and -state together"},
		{name: "city value that looks like a flag", args: []string{"-city", "-json", "-state", "IA"}, city: "-json", state: "IA"},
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

func TestRunJSON(t *testing.T) {
	svc, closeFn := forecastServer(t)
	defer closeFn()

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"50583", "-json"}, &stdout, &stderr, svc)
	if code != 0 {
		t.Fatalf("exit = %d\nstdout %s\nstderr %s", code, stdout.String(), stderr.String())
	}
	var got forecast.Report
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	if got.Location != "Sac City, IA" || got.Lat != "42.4171" || got.Lon != "-94.9960" || got.Mode != "daily" {
		t.Fatalf("header = %+v", got)
	}
	if len(got.Periods) != 2 || got.Periods[0].DetailedForecast != "Sunny. High near 64." {
		t.Fatalf("periods = %+v", got.Periods)
	}
	if len(got.Alerts) != 1 || got.Alerts[0].Event != "Frost Advisory" {
		t.Fatalf("alerts = %+v", got.Alerts)
	}

	stdout.Reset()
	code = runCLI([]string{"-hourly", "-city", "Sac City", "-state", "ia"}, &stdout, &stderr, svc)
	if code != 0 {
		t.Fatalf("hourly exit = %d\n%s", code, stdout.String())
	}
	got = forecast.Report{}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != "hourly" || len(got.Periods) != 1 {
		t.Fatalf("hourly = %+v", got)
	}
}

func TestJSONModeErrorExit(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		kind       string
		wantCode   string
		wantMsg    string
		wantInput  string
		wantStatus int
		wantSvc    string
	}{
		{name: "city without state", args: []string{"-city", "Sac City", "-json"}, wantCode: forecast.CodeInvalidArgs, wantMsg: "pass -city and -state together", wantInput: "Sac City"},
		{name: "invalid state", args: []string{"-city", "Springfield", "-json", "-state", "Missouri"}, wantCode: forecast.CodeInvalidArgs, wantMsg: `state must be a 2-letter US state or DC, got "Missouri"`, wantInput: "Springfield Missouri"},
		{name: "invalid zip", args: []string{"abcde"}, wantCode: forecast.CodeInvalidZIP, wantMsg: `ZIP must be 5 digits (or ZIP+4), got "abcde"`, wantInput: "abcde"},
		{name: "missing zip", args: []string{"-json"}, wantCode: forecast.CodeMissingZIP, wantMsg: "ZIP is required"},
		{name: "city not found", args: []string{"-city", "Nowhereville", "-state", "IA", "-json"}, kind: "notfound", wantCode: forecast.CodeGeocodeNotFound, wantMsg: "no location for Nowhereville, IA", wantInput: "Nowhereville, IA", wantSvc: forecast.ServiceNominatim},
		{name: "marine forecast 404", args: []string{"99762", "-json"}, kind: "marine", wantCode: forecast.CodeMarineForecast, wantMsg: "no land forecast for that point; try -city and -state", wantInput: "99762", wantStatus: http.StatusNotFound, wantSvc: forecast.ServiceNWS},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(tc.args, &stdout, &stderr, jsonErrorService(t, tc.kind))
			if code != 1 {
				t.Fatalf("exit = %d; want 1\nstdout %s\nstderr %s", code, stdout.String(), stderr.String())
			}
			var root map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &root); err != nil {
				t.Fatalf("stdout is not JSON: %v\n%s", err, stdout.String())
			}
			errObj, ok := root["error"].(map[string]any)
			if !ok || errObj == nil {
				t.Fatalf("missing error object: %s", stdout.String())
			}
			if errObj["code"] != tc.wantCode || errObj["message"] != tc.wantMsg {
				t.Fatalf("code=%v message=%v; want code=%s message=%s\n%s", errObj["code"], errObj["message"], tc.wantCode, tc.wantMsg, stdout.String())
			}
			if tc.wantInput == "" {
				if _, present := errObj["input"]; present {
					t.Fatalf("input should be omitted: %v", errObj["input"])
				}
			} else if errObj["input"] != tc.wantInput {
				t.Fatalf("input = %v; want %q", errObj["input"], tc.wantInput)
			}
			if tc.wantStatus == 0 {
				if _, present := errObj["httpStatus"]; present {
					t.Errorf("httpStatus should be omitted: %v", errObj["httpStatus"])
				}
			} else if errObj["httpStatus"] != float64(tc.wantStatus) {
				t.Errorf("httpStatus = %v; want %d", errObj["httpStatus"], tc.wantStatus)
			}
			if tc.wantSvc == "" {
				if _, present := errObj["service"]; present {
					t.Errorf("service should be omitted: %v", errObj["service"])
				}
			} else if errObj["service"] != tc.wantSvc {
				t.Errorf("service = %v; want %s", errObj["service"], tc.wantSvc)
			}
		})
	}
}

func forecastServer(t *testing.T) (*nws.Service, func()) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search":
			fmt.Fprint(w, `[{"lat":"42.4170794","lon":"-94.9959818","display_name":"Sac City, Iowa"}]`)
		case strings.HasPrefix(r.URL.Path, "/points/"):
			fmt.Fprintf(w, `{
				"properties": {
					"forecast": %q,
					"forecastHourly": %q,
					"relativeLocation": {"properties": {"city": "Sac City", "state": "IA"}}
				}
			}`, srv.URL+"/forecast", srv.URL+"/hourly")
		case r.URL.Path == "/forecast":
			fmt.Fprint(w, `{
				"properties": {"periods": [{
					"name": "Today",
					"startTime": "2026-11-19T06:00:00-06:00",
					"temperature": 64,
					"temperatureUnit": "F",
					"windSpeed": "2 to 10 mph",
					"windDirection": "SW",
					"shortForecast": "Sunny",
					"detailedForecast": "Sunny. High near 64.",
					"isDaytime": true
				}, {
					"name": "Tonight",
					"temperature": 44,
					"temperatureUnit": "F",
					"windSpeed": "2 to 8 mph",
					"windDirection": "SE",
					"shortForecast": "Mostly Cloudy",
					"isDaytime": false
				}]}
			}`)
		case r.URL.Path == "/hourly":
			fmt.Fprint(w, `{
				"properties": {"periods": [{
					"name": "",
					"startTime": "2026-11-19T14:00:00-06:00",
					"temperature": 63,
					"temperatureUnit": "F",
					"windSpeed": "5 mph",
					"windDirection": "SW",
					"shortForecast": "Sunny",
					"isDaytime": true
				}]}
			}`)
		case r.URL.Path == "/alerts/active":
			fmt.Fprint(w, `{
				"features": [{"properties": {
					"event": "Frost Advisory",
					"headline": "Frost Advisory until Friday morning",
					"severity": "Minor",
					"description": "Frost is expected.",
					"ends": "2026-11-20T08:00:00-06:00"
				}}]
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	return newTestService(srv.URL, srv.URL), srv.Close
}

func jsonErrorService(t *testing.T, kind string) *nws.Service {
	t.Helper()
	if kind == "" {
		return newTestService("http://nominatim.test", "http://weather.test")
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch kind {
		case "notfound":
			if r.URL.Path == "/search" {
				fmt.Fprint(w, `[]`)
				return
			}
		case "marine":
			switch {
			case r.URL.Path == "/search":
				fmt.Fprint(w, `[{"lat":"64.5011","lon":"-165.4064","display_name":"Nome, Alaska"}]`)
				return
			case strings.HasPrefix(r.URL.Path, "/points/"):
				fmt.Fprintf(w, `{"properties":{"forecast":%q,"forecastHourly":%q}}`, srv.URL+"/forecast", srv.URL+"/hourly")
				return
			case r.URL.Path == "/forecast":
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"title":"Marine Forecast Not Supported","status":404,"detail":"No land forecast is available for this marine location."}`)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	svc := newTestService(srv.URL, srv.URL)
	svc.Attempts = 1
	return svc
}

func newTestService(nominatim, nwsURL string) *nws.Service {
	return &nws.Service{
		Client:    &http.Client{Timeout: 2 * time.Second},
		Nominatim: nominatim,
		NWS:       nwsURL,
		UserAgent: "gowx-test",
		Attempts:  4,
		BaseWait:  time.Millisecond,
	}
}
