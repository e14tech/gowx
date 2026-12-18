package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

func TestWriteDailyStartsInDaytime(t *testing.T) {
	var buf bytes.Buffer
	writeReport(&buf, forecast.Report{
		Location: "Sac City, IA",
		Lat:      "42.4171",
		Lon:      "-94.9960",
		Periods: []forecast.Period{
			{Name: "Today", IsDaytime: true, Temperature: 64, TemperatureUnit: "F", WindSpeed: "2 to 10 mph", WindDirection: "SW", ShortForecast: "Sunny", DetailedForecast: "Sunny. High near 64."},
			{Name: "Tonight", IsDaytime: false, Temperature: 44, TemperatureUnit: "F", ShortForecast: "Mostly Cloudy"},
			{Name: "Friday", IsDaytime: true, Temperature: 67, TemperatureUnit: "F", ShortForecast: "Mostly Sunny"},
			{Name: "Friday Night", IsDaytime: false, Temperature: 52, TemperatureUnit: "F"},
		},
	})
	out := buf.String()
	if !strings.Contains(out, "Today: high 64°F, wind 2 to 10 mph SW") {
		t.Fatalf("today line missing:\n%s", out)
	}
	if !strings.Contains(out, "Today            high 64°F, low 44°F, Sunny") {
		t.Fatalf("compact line missing:\n%s", out)
	}
	if !strings.Contains(out, "ALERTS\nnone") {
		t.Fatalf("alerts:\n%s", out)
	}
}

func TestWriteHourlyUsesStartTimeWhenNameEmpty(t *testing.T) {
	var buf bytes.Buffer
	writeReport(&buf, forecast.Report{
		Location: "Sac City, IA",
		Lat:      "42.4171",
		Lon:      "-94.9960",
		Mode:     "hourly",
		Periods: []forecast.Period{{
			StartTime: "2026-11-19T11:00:00-06:00", Temperature: 54, TemperatureUnit: "F",
			WindSpeed: "10 mph", WindDirection: "W", ShortForecast: "Sunny",
		}},
	})
	if !strings.Contains(buf.String(), "Thu 11 AM: 54°F, wind 10 mph W, Sunny") {
		t.Fatalf("start time not used as the label:\n%s", buf.String())
	}
}

func TestPairDaysLimitsToSeven(t *testing.T) {
	periods := make([]forecast.Period, 0, 20)
	for i := 0; i < 10; i++ {
		periods = append(periods,
			forecast.Period{Name: fmt.Sprintf("Day%d", i), IsDaytime: true, Temperature: 40 + i, TemperatureUnit: "F", ShortForecast: "Sun"},
			forecast.Period{Name: "Night", IsDaytime: false, Temperature: 20 + i, TemperatureUnit: "F"},
		)
	}
	days := pairDays(periods)
	if len(days) != 7 {
		t.Fatalf("got %d days, want 7", len(days))
	}
}
