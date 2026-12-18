package nws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

func TestNWSJSON(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/geo+json" {
			t.Errorf("%s Accept = %q", r.URL.Path, r.Header.Get("Accept"))
		}
		if r.Header.Get("User-Agent") != "gowx-test" {
			t.Errorf("%s User-Agent = %q", r.URL.Path, r.Header.Get("User-Agent"))
		}
		switch {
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
				"properties": {
					"periods": [
						{
							"name": "Today",
							"temperature": 64,
							"temperatureUnit": "F",
							"windSpeed": "2 to 10 mph",
							"windDirection": "SW",
							"shortForecast": "Sunny",
							"detailedForecast": "Sunny. High near 64.",
							"isDaytime": true
						},
						{
							"name": "Tonight",
							"temperature": 44,
							"temperatureUnit": "F",
							"windSpeed": "2 to 8 mph",
							"windDirection": "SE",
							"shortForecast": "Mostly Cloudy",
							"detailedForecast": "Mostly cloudy. Low around 44.",
							"isDaytime": false
						}
					]
				}
			}`)
		case r.URL.Path == "/hourly":
			fmt.Fprint(w, `{
				"properties": {
					"periods": [
						{
							"name": "",
							"startTime": "2026-11-19T14:00:00-06:00",
							"temperature": 63,
							"temperatureUnit": "F",
							"windSpeed": "5 mph",
							"windDirection": "SW",
							"shortForecast": "Sunny",
							"isDaytime": true
						}
					]
				}
			}`)
		case r.URL.Path == "/alerts/active":
			if got := r.URL.Query().Get("point"); got != "42.4171,-94.9960" {
				t.Errorf("point = %q", got)
			}
			fmt.Fprint(w, `{
				"features": [
					{"properties": {
						"event": "Frost Advisory",
						"headline": "Frost Advisory until Friday morning",
						"severity": "Minor",
						"description": "Frost is expected.",
						"ends": "2026-11-20T08:00:00-06:00"
					}}
				]
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestService(srv.URL, srv.URL)
	ctx := context.Background()

	meta, err := svc.Points(ctx, "42.4171", "-94.9960")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "Sac City, IA" {
		t.Fatalf("name = %q", meta.Name)
	}
	if meta.Forecast == "" || meta.Hourly == "" {
		t.Fatalf("missing forecast URLs: %+v", meta)
	}

	periods, err := svc.Forecast(ctx, meta.Forecast)
	if err != nil {
		t.Fatal(err)
	}
	if len(periods) != 2 || !periods[0].IsDaytime || periods[0].DetailedForecast != "Sunny. High near 64." {
		t.Fatalf("periods = %+v", periods)
	}

	hourly, err := svc.Forecast(ctx, meta.Hourly)
	if err != nil {
		t.Fatal(err)
	}
	if len(hourly) != 1 || hourly[0].StartTime != "2026-11-19T14:00:00-06:00" {
		t.Fatalf("hourly = %+v", hourly)
	}

	alerts, err := svc.Alerts(ctx, "42.4171", "-94.9960")
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 || alerts[0].Event != "Frost Advisory" {
		t.Fatalf("alerts = %+v", alerts)
	}
}

func TestForecastMarine404(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantIs  error
		wantMsg string
		exact   bool
	}{
		{
			name:    "marine title",
			body:    `{"title":"Marine Forecast Not Supported","status":404,"detail":"No land forecast is available for this marine location."}`,
			wantIs:  forecast.ErrMarineForecast,
			wantMsg: "no land forecast for that point; try -city and -state",
			exact:   true,
		},
		{
			name:    "other title",
			body:    `{"title":"Not Found","status":404}`,
			wantIs:  forecast.ErrNWSForecastFailed,
			wantMsg: "HTTP 404",
		},
		{
			name:    "plain text",
			body:    "missing",
			wantIs:  forecast.ErrNWSForecastFailed,
			wantMsg: "HTTP 404",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()

			svc := newTestService(srv.URL, srv.URL)
			svc.Attempts = 1
			_, err := svc.Forecast(context.Background(), srv.URL+"/forecast")
			if err == nil {
				t.Fatal("expected an error")
			}
			if !errors.Is(err, tc.wantIs) {
				t.Fatalf("errors.Is(%v) = false; err = %v", tc.wantIs, err)
			}
			if tc.exact {
				if err.Error() != tc.wantMsg {
					t.Fatalf("err = %q; want %q", err.Error(), tc.wantMsg)
				}
			} else if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("err = %q; want it to contain %q", err.Error(), tc.wantMsg)
			}
			if tc.exact && errors.Is(err, forecast.ErrNWSForecastFailed) {
				t.Fatal("marine 404 should not also be a generic forecast failure")
			}
		})
	}
}

func TestAlertsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"features":[]}`)
	}))
	defer srv.Close()

	alerts, err := newTestService(srv.URL, srv.URL).Alerts(context.Background(), "42.4171", "-94.9960")
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 0 {
		t.Fatalf("got %#v", alerts)
	}
}
