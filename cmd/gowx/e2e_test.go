package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

func TestEndToEndWXUS(t *testing.T) {
	dir := t.TempDir()
	wxUS := filepath.Join(dir, hostProviderName("wx-us"))
	buildPackage(t, "github.com/e14tech/gowx/v2/cmd/wx-us", wxUS)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch {
		case r.URL.Path == "/search":
			q := r.URL.Query()
			if q.Get("postalcode") == "50583" || (q.Get("city") == "Sac City" && q.Get("state") == "IA") {
				fmt.Fprint(w, `[{"lat":"42.4170794","lon":"-94.9959818","display_name":"Sac City, Iowa"}]`)
				return
			}
			fmt.Fprint(w, `[]`)
		case strings.HasPrefix(r.URL.Path, "/points/"):
			fmt.Fprintf(w, `{"properties":{"forecast":%q,"forecastHourly":%q,"relativeLocation":{"properties":{"city":"Sac City","state":"IA"}}}}`, base+"/forecast", base+"/hourly")
		case r.URL.Path == "/forecast":
			fmt.Fprint(w, `{"properties":{"periods":[{"name":"Today","temperature":64,"temperatureUnit":"F","windSpeed":"2 to 10 mph","windDirection":"SW","shortForecast":"Sunny","detailedForecast":"Sunny. High near 64.","isDaytime":true},{"name":"Tonight","temperature":44,"temperatureUnit":"F","windSpeed":"2 to 8 mph","windDirection":"SE","shortForecast":"Mostly Cloudy","isDaytime":false}]}}`)
		case r.URL.Path == "/hourly":
			fmt.Fprint(w, `{"properties":{"periods":[{"startTime":"2026-11-19T14:00:00-06:00","temperature":63,"temperatureUnit":"F","windSpeed":"5 mph","windDirection":"SW","shortForecast":"Sunny","isDaytime":true}]}}`)
		case r.URL.Path == "/alerts/active":
			fmt.Fprint(w, `{"features":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("WX_US_NOMINATIM", srv.URL)
	t.Setenv("WX_US_NWS", srv.URL)

	t.Run("pretty zip", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"-country", "us", "50583"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
		if code != 0 {
			t.Fatalf("exit = %d\nstdout %s\nstderr %s", code, stdout.String(), stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "Sac City, IA (42.4171, -94.9960)") {
			t.Fatalf("header missing:\n%s", out)
		}
		if !strings.Contains(out, "Today: high 64°F, wind 2 to 10 mph SW") {
			t.Fatalf("today missing:\n%s", out)
		}
		if !strings.Contains(out, "ALERTS\nnone") {
			t.Fatalf("alerts missing:\n%s", out)
		}
	})

	t.Run("json city state", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"-json", "-country", "us", "-city", "Sac City", "-state", "ia"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
		if code != 0 {
			t.Fatalf("exit = %d\nstdout %s\nstderr %s", code, stdout.String(), stderr.String())
		}
		var got forecast.Report
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Location != "Sac City, IA" || got.Mode != "daily" {
			t.Fatalf("report = %+v", got)
		}
	})

	t.Run("hourly json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"50583", "-hourly", "-json", "-country", "us"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
		if code != 0 {
			t.Fatalf("exit = %d\n%s %s", code, stdout.String(), stderr.String())
		}
		var got forecast.Report
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Mode != "hourly" || len(got.Periods) != 1 {
			t.Fatalf("hourly = %+v", got)
		}
	})

	t.Run("invalid zip text", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"-country", "us", "abcde"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
		if code != 1 {
			t.Fatalf("exit = %d", code)
		}
		if stderr.String() != "gowx: ZIP must be 5 digits (or ZIP+4), got \"abcde\"\n" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("invalid state json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"-country", "us", "-json", "-city", "Springfield", "-state", "Missouri"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
		if code != 1 {
			t.Fatalf("exit = %d", code)
		}
		var env forecast.Envelope
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("%v\n%s", err, stdout.String())
		}
		if env.Error.Code != forecast.CodeInvalidArgs || env.Error.Message != `state must be a 2-letter US state or DC, got "Missouri"` {
			t.Fatalf("error = %+v", env.Error)
		}
	})

	t.Run("missing zip json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"-country", "us", "-json"}, strings.NewReader(""), &stdout, &stderr, nil, dir)
		if code != 1 {
			t.Fatalf("exit = %d stdout %s", code, stdout.String())
		}
		var env forecast.Envelope
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if env.Error.Code != forecast.CodeMissingZIP || env.Error.Message != "ZIP is required" {
			t.Fatalf("error = %+v", env.Error)
		}
	})
}

func buildPackage(t *testing.T, pkg, dest string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", dest, pkg)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, out)
	}
}
