package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

func writeReport(w io.Writer, rep forecast.Report) {
	fmt.Fprintf(w, "%s (%s, %s)\n\n", rep.Location, rep.Lat, rep.Lon)
	if rep.Mode == "hourly" {
		writeHourly(w, rep.Periods)
	} else {
		writeDaily(w, rep.Periods)
	}
	fmt.Fprintln(w)
	writeAlerts(w, rep.Alerts)
}

type daySummary struct {
	name    string
	high    int
	low     int
	hasLow  bool
	unit    string
	lowUnit string
	short   string
}

func writeDaily(w io.Writer, periods []forecast.Period) {
	if len(periods) == 0 {
		fmt.Fprintln(w, "No forecast periods returned.")
		return
	}
	cur := periods[0]
	kind := "high"
	if !cur.IsDaytime {
		kind = "low"
	}
	fmt.Fprintln(w, "TODAY")
	fmt.Fprintf(w, "%s: %s %d°%s, wind %s\n", cur.Name, kind, cur.Temperature, cur.TemperatureUnit, windText(cur))
	if cur.DetailedForecast != "" {
		fmt.Fprintln(w, cur.DetailedForecast)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "NEXT 7 DAYS")
	days := pairDays(periods)
	if len(days) == 0 {
		fmt.Fprintln(w, "(no daytime periods)")
		return
	}
	for _, d := range days {
		low := "—"
		if d.hasLow {
			low = fmt.Sprintf("%d°%s", d.low, d.lowUnit)
		}
		fmt.Fprintf(w, "%-16s high %d°%s, low %s, %s\n", d.name, d.high, d.unit, low, d.short)
	}
}

func writeHourly(w io.Writer, periods []forecast.Period) {
	fmt.Fprintln(w, "HOURLY")
	if len(periods) == 0 {
		fmt.Fprintln(w, "No forecast periods returned.")
		return
	}
	for _, p := range periods {
		fmt.Fprintf(w, "%s: %d°%s, wind %s, %s\n", periodLabel(p), p.Temperature, p.TemperatureUnit, windText(p), p.ShortForecast)
	}
}

func periodLabel(p forecast.Period) string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	t, err := time.Parse(time.RFC3339, p.StartTime)
	if err != nil {
		if p.StartTime != "" {
			return p.StartTime
		}
		return "Forecast"
	}
	return t.Format("Mon 3 PM")
}

func writeAlerts(w io.Writer, alerts []forecast.Alert) {
	fmt.Fprintln(w, "ALERTS")
	if len(alerts) == 0 {
		fmt.Fprintln(w, "none")
		return
	}
	for _, a := range alerts {
		if a.Severity != "" {
			fmt.Fprintf(w, "- %s (%s)\n", a.Event, a.Severity)
		} else {
			fmt.Fprintf(w, "- %s\n", a.Event)
		}
		if h := strings.Join(strings.Fields(a.Headline), " "); h != "" {
			fmt.Fprintf(w, "  %s\n", h)
		}
	}
}

func windText(p forecast.Period) string {
	w := strings.TrimSpace(p.WindSpeed + " " + p.WindDirection)
	if w == "" {
		return "n/a"
	}
	return w
}

func pairDays(periods []forecast.Period) []daySummary {
	const maxDays = 7
	days := make([]daySummary, 0, maxDays)
	for i := 0; i < len(periods) && len(days) < maxDays; {
		p := periods[i]
		if !p.IsDaytime {
			i++
			continue
		}
		d := daySummary{
			name:  p.Name,
			high:  p.Temperature,
			unit:  p.TemperatureUnit,
			short: p.ShortForecast,
		}
		i++
		if i < len(periods) && !periods[i].IsDaytime {
			d.low = periods[i].Temperature
			d.lowUnit = periods[i].TemperatureUnit
			d.hasLow = true
			i++
		}
		days = append(days, d)
	}
	return days
}

func writeList(w io.Writer, providers []InstalledProvider) {
	if len(providers) == 0 {
		fmt.Fprintln(w, "No wx-<cc> providers found on PATH.")
		return
	}
	fmt.Fprintln(w, "Installed providers:")
	for _, p := range providers {
		fmt.Fprintf(w, "  %s  %s  %s\n", p.Code, p.Name, p.Path)
	}
}
