package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// nominatimPlace is one element of the search JSON array.
// The json tag is the key in the response. encoding/json copies "lat"
// into Lat even though the names differ, and it skips keys we do not list.
// Nominatim sends coordinates as strings, not numbers, so these fields are strings.
type nominatimPlace struct {
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	DisplayName string `json:"display_name"`
}

// location is the place to forecast. A ZIP fills zip and uses postalcode
// search. A city fills city and state and uses Nominatim's structured
// search. parseArgs sets only one of the two.
type location struct {
	zip   string
	city  string
	state string
}

// label is the place as the user named it. Errors use this string.
// A ZIP stays the 5-digit code. A city is "Sac City, IA".
func (loc location) label() string {
	if loc.zip != "" {
		return loc.zip
	}
	return loc.city + ", " + loc.state
}

// geocode returns lat and lon for a ZIP or a city, rounded to 4 decimals,
// plus the display name from display_name. The error goes back to the
// caller instead of exiting here, so main can print it and tests can
// check it. %w wraps the cause; errors.Is can still match it.
func (s *service) geocode(ctx context.Context, loc location) (lat, lon, name string, err error) {
	// Build the query with net/url. fmt.Sprintf is the wrong tool: a
	// hand-written "United%20States" contains %20S, and Sprintf treats
	// that as a format verb (go vet reports an unknown verb 'S').
	// Values.Encode escapes the space for us.
	u, err := url.Parse(strings.TrimRight(s.nominatim, "/") + "/search")
	if err != nil {
		return "", "", "", opErr(errGeocodeFailed, serviceNominatim, loc.label(), fmt.Sprintf("nominatim url: %s", err.Error()), err)
	}
	q := u.Query()
	// Structured search takes city and state as their own parameters.
	// A ZIP keeps the postalcode query. country and format are the same
	// either way. state is the 2-letter code, which Nominatim accepts.
	if loc.zip != "" {
		q.Set("postalcode", loc.zip)
	} else {
		q.Set("city", loc.city)
		q.Set("state", loc.state)
	}
	q.Set("country", "United States")
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	// The body is a JSON array of place objects, not one object and not
	// a two-element [lat, lon] array. A slice is the matching Go type.
	var places []nominatimPlace
	place := loc.label()
	if err := s.getJSON(ctx, u.String(), false, &places); err != nil {
		return "", "", "", opErr(errGeocodeFailed, serviceNominatim, place, fmt.Sprintf("geocode %s: %s", place, err.Error()), err)
	}
	if len(places) == 0 {
		if loc.zip != "" {
			return "", "", "", opErr(errGeocodeNotFound, serviceNominatim, place, fmt.Sprintf("no location for ZIP %s", loc.zip), nil)
		}
		return "", "", "", opErr(errGeocodeNotFound, serviceNominatim, place, fmt.Sprintf("no location for %s", place), nil)
	}
	// Nominatim orders hits with the best match first.
	lat, err = round4(places[0].Lat)
	if err != nil {
		return "", "", "", opErr(errGeocodeFailed, serviceNominatim, place, fmt.Sprintf("geocode %s: %s", place, err.Error()), err)
	}
	lon, err = round4(places[0].Lon)
	if err != nil {
		return "", "", "", opErr(errGeocodeFailed, serviceNominatim, place, fmt.Sprintf("geocode %s: %s", place, err.Error()), err)
	}
	return lat, lon, strings.TrimSpace(places[0].DisplayName), nil
}

// round4 formats a coordinate with 4 digits after the decimal.
// NWS asks for latitude and longitude rounded to 4 decimals.
func round4(raw string) (string, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return "", fmt.Errorf("coordinate %q: %w", raw, err)
	}
	return strconv.FormatFloat(v, 'f', 4, 64), nil
}
