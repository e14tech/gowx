package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReportJSONRoundTrip(t *testing.T) {
	in := Report{
		Location: "Sac City, IA",
		Lat:      "42.4171",
		Lon:      "-94.9960",
		Mode:     "daily",
		Periods: []period{
			{
				Name:             "Today",
				StartTime:        "2026-11-19T06:00:00-06:00",
				Temperature:      64,
				TemperatureUnit:  "F",
				WindSpeed:        "2 to 10 mph",
				WindDirection:    "SW",
				ShortForecast:    "Sunny",
				DetailedForecast: "Sunny. High near 64.",
				IsDaytime:        true,
			},
			{
				Name:            "Tonight",
				Temperature:     44,
				TemperatureUnit: "F",
				WindSpeed:       "2 to 8 mph",
				WindDirection:   "SE",
				ShortForecast:   "Mostly Cloudy",
				IsDaytime:       false,
			},
		},
		Alerts: []alert{
			{
				Event:       "Frost Advisory",
				Headline:    "Frost Advisory until Friday morning",
				Severity:    "Minor",
				Description: "Frost is expected.",
				Ends:        "2026-11-20T08:00:00-06:00",
			},
			{Event: "Test Alert"},
		},
	}

	var buf bytes.Buffer
	if err := writeJSON(&buf, in); err != nil {
		t.Fatal(err)
	}
	raw := buf.String()
	if strings.Count(raw, `"detailedForecast"`) != 1 {
		t.Fatalf("empty detailedForecast should be omitted:\n%s", raw)
	}
	if strings.Count(raw, `"ends"`) != 1 || strings.Count(raw, `"description"`) != 1 {
		t.Fatalf("optional alert fields should appear only when set:\n%s", raw)
	}

	var got Report
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Location != in.Location || got.Lat != in.Lat || got.Lon != in.Lon || got.Mode != in.Mode {
		t.Fatalf("header = %+v", got)
	}
	if len(got.Periods) != 2 || got.Periods[0] != in.Periods[0] || got.Periods[1] != in.Periods[1] {
		t.Fatalf("periods = %+v", got.Periods)
	}
	if len(got.Alerts) != 2 || got.Alerts[0] != in.Alerts[0] || got.Alerts[1] != in.Alerts[1] {
		t.Fatalf("alerts = %+v", got.Alerts)
	}

	// A tool should see arrays, not null, when there is nothing to list.
	buf.Reset()
	if err := writeJSON(&buf, Report{Location: "X", Lat: "1.0000", Lon: "-2.0000", Mode: "hourly"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"periods":[]`) || !strings.Contains(buf.String(), `"alerts":[]`) {
		t.Fatalf("nil slices encoded as null:\n%s", buf.String())
	}
}

func TestJSONError(t *testing.T) {
	err := opErr(errMissingZIP, "", "", "ZIP is required", nil)
	info, raw := decodeJSONError(t, err)
	if info.Code != codeMissingZIP || info.Message != "ZIP is required" || info.Retryable {
		t.Fatalf("info = %+v", info)
	}
	if info.Hint != "Ask for a 5-digit US ZIP code." {
		t.Fatalf("hint = %q", info.Hint)
	}
	if _, ok := raw["httpStatus"]; ok {
		t.Fatalf("missing ZIP should omit httpStatus: %v", raw)
	}
	if _, ok := raw["service"]; ok || raw["input"] != nil {
		t.Fatalf("missing ZIP should omit service and input: %v", raw)
	}

	// Text mode still prints the plain sentence on stderr.
	_, argErr := parseArgs([]string{"51501", "50583"})
	var stdout, stderr bytes.Buffer
	writeFailure(false, argErr, &stdout, &stderr)
	if stdout.Len() != 0 || stderr.String() != "gowx: too many arguments\n" {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}
}

func TestRunJSONMissingZIP(t *testing.T) {
	stdin := &failReader{}
	var stdout bytes.Buffer
	// The transport fails the test if -json tries the network or a prompt.
	svc := &service{
		client:    &http.Client{Transport: rejectTransport{t: t}},
		nominatim: "http://nominatim.test",
		nws:       "http://weather.test",
		attempts:  1,
	}
	err := runService(config{json: true}, svc, stdin, &stdout)
	if err == nil || err.Error() != "ZIP is required" {
		t.Fatalf("error = %v", err)
	}
	if stdin.read {
		t.Fatal("prompted for a ZIP on stdin")
	}
	if stdout.Len() != 0 {
		t.Fatalf("wrote %q before returning the error", stdout.String())
	}

	var stderr bytes.Buffer
	writeFailure(true, err, &stdout, &stderr)
	info, _ := decodeJSONError(t, err)
	if info.Code != codeMissingZIP || info.Message != "ZIP is required" || stderr.Len() != 0 {
		t.Fatalf("info = %+v stderr %q", info, stderr.String())
	}
}

func TestRunJSON(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search":
			fmt.Fprint(w, `[{"lat":"42.4170794","lon":"-94.9959818","display_name":"Sac City, Iowa"}]`)
		case strings.HasPrefix(r.URL.Path, "/points/"):
			if r.URL.Path != "/points/42.4171,-94.9960" {
				t.Errorf("path = %s", r.URL.Path)
			}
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
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL)
	stdin := &failReader{}

	var daily bytes.Buffer
	if err := runService(config{zip: "50583", json: true}, svc, stdin, &daily); err != nil {
		t.Fatal(err)
	}
	if stdin.read {
		t.Fatal("read stdin")
	}
	var got Report
	if err := json.Unmarshal(daily.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, daily.String())
	}
	if got.Location != "Sac City, IA" || got.Lat != "42.4171" || got.Lon != "-94.9960" || got.Mode != "daily" {
		t.Fatalf("header = %+v", got)
	}
	if len(got.Periods) != 2 || got.Periods[0].DetailedForecast != "Sunny. High near 64." || got.Periods[0].Temperature != 64 {
		t.Fatalf("periods = %+v", got.Periods)
	}
	if got.Periods[1].DetailedForecast != "" || strings.Contains(daily.String(), `"detailedForecast":""`) {
		t.Fatalf("tonight should omit an empty detailed forecast:\n%s", daily.String())
	}
	if len(got.Alerts) != 1 || got.Alerts[0].Event != "Frost Advisory" || got.Alerts[0].Description != "Frost is expected." || got.Alerts[0].Ends != "2026-11-20T08:00:00-06:00" {
		t.Fatalf("alerts = %+v", got.Alerts)
	}

	var hourly bytes.Buffer
	if err := runService(config{zip: "50583", hourly: true, json: true}, svc, stdin, &hourly); err != nil {
		t.Fatal(err)
	}
	got = Report{}
	if err := json.Unmarshal(hourly.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != "hourly" || len(got.Periods) != 1 || got.Periods[0].StartTime != "2026-11-19T14:00:00-06:00" || got.Periods[0].WindSpeed != "5 mph" {
		t.Fatalf("hourly = %+v", got)
	}
	if strings.Contains(hourly.String(), `"name":""`) {
		t.Fatalf("empty hourly name should be omitted:\n%s", hourly.String())
	}
}

func TestRunJSONFetchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	err := runService(config{zip: "50583", json: true}, newTestService(srv.URL, srv.URL), &failReader{}, &stdout)
	if err == nil {
		t.Fatal("expected an error")
	}
	if stdout.Len() != 0 {
		t.Fatalf("wrote a report on failure: %s", stdout.String())
	}
	writeFailure(true, err, &stdout, &stderr)
	info, raw := decodeJSONError(t, err)
	if info.Code != codeGeocodeFailed || info.Service != serviceNominatim || info.HTTPStatus != 404 || info.Retryable || info.Input != "50583" {
		t.Fatalf("info = %+v", info)
	}
	if !strings.Contains(info.Message, "404") || stderr.Len() != 0 {
		t.Fatalf("message %q stderr %q", info.Message, stderr.String())
	}
	if raw["httpStatus"] == nil || raw["service"] == nil {
		t.Fatalf("status and service should be present: %v", raw)
	}
}

type failReader struct{ read bool }

func (r *failReader) Read([]byte) (int, error) {
	r.read = true
	return 0, errors.New("stdin should not be read")
}

type rejectTransport struct{ t *testing.T }

func (r rejectTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.t.Error("HTTP call in -json mode without a ZIP")
	return nil, errors.New("no network in this test")
}
