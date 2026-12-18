package nws

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

type nominatimPlace struct {
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	DisplayName string `json:"display_name"`
}

// Location is the place to forecast. A ZIP fills ZIP and uses postalcode
// search. A city fills City and State and uses Nominatim's structured search.
type Location struct {
	ZIP   string
	City  string
	State string
}

// Label is the place as the user named it. Errors use this string.
func (loc Location) Label() string {
	if loc.ZIP != "" {
		return loc.ZIP
	}
	return loc.City + ", " + loc.State
}

// Geocode returns lat and lon for a ZIP or a city, rounded to 4 decimals,
// plus the display name from display_name.
func (s *Service) Geocode(ctx context.Context, loc Location) (lat, lon, name string, err error) {
	u, err := url.Parse(strings.TrimRight(s.Nominatim, "/") + "/search")
	if err != nil {
		return "", "", "", forecast.OpErr(forecast.ErrGeocodeFailed, forecast.ServiceNominatim, loc.Label(), fmt.Sprintf("nominatim url: %s", err.Error()), err)
	}
	q := u.Query()
	if loc.ZIP != "" {
		q.Set("postalcode", loc.ZIP)
	} else {
		q.Set("city", loc.City)
		q.Set("state", loc.State)
	}
	q.Set("country", "United States")
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	var places []nominatimPlace
	place := loc.Label()
	if err := s.GetJSON(ctx, u.String(), false, &places); err != nil {
		return "", "", "", forecast.OpErr(forecast.ErrGeocodeFailed, forecast.ServiceNominatim, place, fmt.Sprintf("geocode %s: %s", place, err.Error()), err)
	}
	if len(places) == 0 {
		if loc.ZIP != "" {
			return "", "", "", forecast.OpErr(forecast.ErrGeocodeNotFound, forecast.ServiceNominatim, place, fmt.Sprintf("no location for ZIP %s", loc.ZIP), nil)
		}
		return "", "", "", forecast.OpErr(forecast.ErrGeocodeNotFound, forecast.ServiceNominatim, place, fmt.Sprintf("no location for %s", place), nil)
	}
	lat, err = round4(places[0].Lat)
	if err != nil {
		return "", "", "", forecast.OpErr(forecast.ErrGeocodeFailed, forecast.ServiceNominatim, place, fmt.Sprintf("geocode %s: %s", place, err.Error()), err)
	}
	lon, err = round4(places[0].Lon)
	if err != nil {
		return "", "", "", forecast.OpErr(forecast.ErrGeocodeFailed, forecast.ServiceNominatim, place, fmt.Sprintf("geocode %s: %s", place, err.Error()), err)
	}
	return lat, lon, strings.TrimSpace(places[0].DisplayName), nil
}

func round4(raw string) (string, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return "", fmt.Errorf("coordinate %q: %w", raw, err)
	}
	return strconv.FormatFloat(v, 'f', 4, 64), nil
}
