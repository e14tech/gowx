// Package forecast is the shared JSON contract spoken by gowx, wx-<cc>
// providers, and tools such as ollama-door.
package forecast

import (
	"encoding/json"
	"io"
)

// Report is one forecast. The text view and JSON both use this value.
// The json tags are the field names in the JSON object.
type Report struct {
	Location string   `json:"location"`
	Lat      string   `json:"lat"`
	Lon      string   `json:"lon"`
	Mode     string   `json:"mode"`
	Periods  []Period `json:"periods"`
	Alerts   []Alert  `json:"alerts"`
}

// Period is one block of a forecast (a daytime high or a nighttime low).
// Hourly periods usually leave Name empty and put the clock time in StartTime.
// DetailedForecast is left out of the JSON when the provider did not send one.
type Period struct {
	Name             string `json:"name,omitempty"`
	StartTime        string `json:"startTime,omitempty"`
	Temperature      int    `json:"temperature"`
	TemperatureUnit  string `json:"temperatureUnit"`
	WindSpeed        string `json:"windSpeed"`
	WindDirection    string `json:"windDirection"`
	ShortForecast    string `json:"shortForecast"`
	DetailedForecast string `json:"detailedForecast,omitempty"`
	IsDaytime        bool   `json:"isDaytime"`
}

// Alert is one active weather alert. Description and Ends are omitted when
// the alert does not include them.
type Alert struct {
	Event       string `json:"event"`
	Headline    string `json:"headline,omitempty"`
	Severity    string `json:"severity,omitempty"`
	Description string `json:"description,omitempty"`
	Ends        string `json:"ends,omitempty"`
}

// WriteJSON writes rep as one JSON object. Nil slices become empty arrays
// so a tool always sees "periods" and "alerts", not null.
func WriteJSON(w io.Writer, rep Report) error {
	if rep.Periods == nil {
		rep.Periods = []Period{}
	}
	if rep.Alerts == nil {
		rep.Alerts = []Alert{}
	}
	return json.NewEncoder(w).Encode(rep)
}
