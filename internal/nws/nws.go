package nws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

// PointMeta is the forecast URLs and place name from /points.
type PointMeta struct {
	Forecast string
	Hourly   string
	Name     string
}

type pointsResponse struct {
	Properties struct {
		Forecast         string `json:"forecast"`
		ForecastHourly   string `json:"forecastHourly"`
		RelativeLocation struct {
			Properties struct {
				City  string `json:"city"`
				State string `json:"state"`
			} `json:"properties"`
		} `json:"relativeLocation"`
	} `json:"properties"`
}

type forecastResponse struct {
	Properties struct {
		Periods []forecast.Period `json:"periods"`
	} `json:"properties"`
}

type alertsResponse struct {
	Features []struct {
		Properties forecast.Alert `json:"properties"`
	} `json:"features"`
}

func (s *Service) Points(ctx context.Context, lat, lon string) (PointMeta, error) {
	raw := strings.TrimRight(s.NWS, "/") + "/points/" + lat + "," + lon
	var resp pointsResponse
	if err := s.GetJSON(ctx, raw, true, &resp); err != nil {
		return PointMeta{}, forecast.OpErr(forecast.ErrNWSPointsFailed, forecast.ServiceNWS, "", fmt.Sprintf("points %s,%s: %s", lat, lon, err.Error()), err)
	}
	if resp.Properties.Forecast == "" {
		return PointMeta{}, forecast.OpErr(forecast.ErrNWSPointsFailed, forecast.ServiceNWS, "", fmt.Sprintf("points %s,%s: response missing forecast URL", lat, lon), nil)
	}
	city := resp.Properties.RelativeLocation.Properties.City
	state := resp.Properties.RelativeLocation.Properties.State
	name := strings.TrimSpace(city)
	if city != "" && state != "" {
		name = city + ", " + state
	} else if name == "" {
		name = strings.TrimSpace(state)
	}
	return PointMeta{
		Forecast: resp.Properties.Forecast,
		Hourly:   resp.Properties.ForecastHourly,
		Name:     name,
	}, nil
}

func (s *Service) Forecast(ctx context.Context, forecastURL string) ([]forecast.Period, error) {
	var resp forecastResponse
	if err := s.GetJSON(ctx, forecastURL, true, &resp); err != nil {
		if marineNotSupported(err) {
			return nil, forecast.OpErr(forecast.ErrMarineForecast, forecast.ServiceNWS, "", "no land forecast for that point; try -city and -state", err)
		}
		return nil, forecast.OpErr(forecast.ErrNWSForecastFailed, forecast.ServiceNWS, "", fmt.Sprintf("forecast: %s", err.Error()), err)
	}
	return resp.Properties.Periods, nil
}

func marineNotSupported(err error) bool {
	var se *forecast.StatusError
	return errors.As(err, &se) && se.Status == http.StatusNotFound && se.Title == "Marine Forecast Not Supported"
}

func (s *Service) Alerts(ctx context.Context, lat, lon string) ([]forecast.Alert, error) {
	u, err := url.Parse(strings.TrimRight(s.NWS, "/") + "/alerts/active")
	if err != nil {
		return nil, forecast.OpErr(forecast.ErrNWSAlertsFailed, forecast.ServiceNWS, "", fmt.Sprintf("alerts url: %s", err.Error()), err)
	}
	q := u.Query()
	q.Set("point", lat+","+lon)
	u.RawQuery = q.Encode()

	var resp alertsResponse
	if err := s.GetJSON(ctx, u.String(), true, &resp); err != nil {
		return nil, forecast.OpErr(forecast.ErrNWSAlertsFailed, forecast.ServiceNWS, "", fmt.Sprintf("alerts: %s", err.Error()), err)
	}
	out := make([]forecast.Alert, 0, len(resp.Features))
	for _, f := range resp.Features {
		out = append(out, f.Properties)
	}
	return out, nil
}

// Fetch resolves loc and returns a complete forecast report.
func (s *Service) Fetch(ctx context.Context, loc Location, hourly bool) (forecast.Report, error) {
	lat, lon, display, err := s.Geocode(ctx, loc)
	if err != nil {
		return forecast.Report{}, forecast.WithInput(loc.Label(), err)
	}
	meta, err := s.Points(ctx, lat, lon)
	if err != nil {
		return forecast.Report{}, forecast.WithInput(loc.Label(), err)
	}
	name := meta.Name
	if name == "" {
		name = display
	}
	if name == "" {
		if loc.ZIP != "" {
			name = "ZIP " + loc.ZIP
		} else {
			name = loc.Label()
		}
	}

	mode := "daily"
	forecastURL := meta.Forecast
	if hourly {
		if meta.Hourly == "" {
			return forecast.Report{}, forecast.OpErr(forecast.ErrNWSPointsFailed, forecast.ServiceNWS, loc.Label(), fmt.Sprintf("points %s,%s: response missing hourly forecast URL", lat, lon), nil)
		}
		forecastURL = meta.Hourly
		mode = "hourly"
	}
	periods, err := s.Forecast(ctx, forecastURL)
	if err != nil {
		return forecast.Report{}, forecast.WithInput(loc.Label(), err)
	}
	alerts, err := s.Alerts(ctx, lat, lon)
	if err != nil {
		return forecast.Report{}, forecast.WithInput(loc.Label(), err)
	}
	return forecast.Report{
		Location: name,
		Lat:      lat,
		Lon:      lon,
		Mode:     mode,
		Periods:  periods,
		Alerts:   alerts,
	}, nil
}
