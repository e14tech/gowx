package forecast

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestReportJSONRoundTrip(t *testing.T) {
	in := Report{
		Location: "Sac City, IA",
		Lat:      "42.4171",
		Lon:      "-94.9960",
		Mode:     "daily",
		Periods: []Period{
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
		Alerts: []Alert{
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
	if err := WriteJSON(&buf, in); err != nil {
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

	buf.Reset()
	if err := WriteJSON(&buf, Report{Location: "X", Lat: "1.0000", Lon: "-2.0000", Mode: "hourly"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"periods":[]`) || !strings.Contains(buf.String(), `"alerts":[]`) {
		t.Fatalf("nil slices encoded as null:\n%s", buf.String())
	}
}

func TestParseErrorJSON(t *testing.T) {
	info, ok := ParseErrorJSON([]byte(`{"error":{"code":"invalid_zip","message":"bad","hint":"h","retryable":false}}`))
	if !ok || info.Code != "invalid_zip" || info.Message != "bad" {
		t.Fatalf("info=%+v ok=%v", info, ok)
	}
	if _, ok := ParseErrorJSON([]byte(`{"location":"x"}`)); ok {
		t.Fatal("forecast JSON should not parse as an error")
	}
}
