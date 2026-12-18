package nws

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

func TestClassifyHTTPErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		payload string
		call    string
		want    forecast.ErrorInfo
	}{
		{
			name: "geocode 404", status: 404, call: "geocode",
			want: forecast.ErrorInfo{Code: forecast.CodeGeocodeFailed, Service: forecast.ServiceNominatim, Input: "50583", HTTPStatus: 404, Hint: forecast.HintFor(forecast.CodeGeocodeFailed, false)},
		},
		{
			name: "geocode 429", status: 429, call: "geocode",
			want: forecast.ErrorInfo{Code: forecast.CodeGeocodeFailed, Service: forecast.ServiceNominatim, Input: "50583", HTTPStatus: 429, Retryable: true, Hint: forecast.HintFor(forecast.CodeGeocodeFailed, true)},
		},
		{
			name: "geocode empty", status: 200, payload: "[]", call: "geocode",
			want: forecast.ErrorInfo{Code: forecast.CodeGeocodeNotFound, Service: forecast.ServiceNominatim, Input: "50583", Hint: "Ask for a different US ZIP, or a city and state."},
		},
		{
			name: "points 502", status: 502, call: "points",
			want: forecast.ErrorInfo{Code: forecast.CodeNWSPointsFailed, Service: forecast.ServiceNWS, HTTPStatus: 502, Retryable: true, Hint: forecast.HintFor(forecast.CodeNWSPointsFailed, true)},
		},
		{
			name: "forecast 400", status: 400, call: "forecast",
			want: forecast.ErrorInfo{Code: forecast.CodeNWSForecastFailed, Service: forecast.ServiceNWS, HTTPStatus: 400, Hint: forecast.HintFor(forecast.CodeNWSForecastFailed, false)},
		},
		{
			name: "alerts 503", status: 503, call: "alerts",
			want: forecast.ErrorInfo{Code: forecast.CodeNWSAlertsFailed, Service: forecast.ServiceNWS, HTTPStatus: 503, Retryable: true, Hint: forecast.HintFor(forecast.CodeNWSAlertsFailed, true)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 200 {
					fmt.Fprint(w, tc.payload)
					return
				}
				http.Error(w, "nope", tc.status)
			}))
			defer srv.Close()

			svc := newTestService(srv.URL, srv.URL)
			svc.Attempts = 1
			ctx := context.Background()
			var err error
			switch tc.call {
			case "geocode":
				_, _, _, err = svc.Geocode(ctx, Location{ZIP: "50583"})
			case "points":
				_, err = svc.Points(ctx, "42.4171", "-94.9960")
			case "forecast":
				_, err = svc.Forecast(ctx, srv.URL+"/forecast")
			case "alerts":
				_, err = svc.Alerts(ctx, "42.4171", "-94.9960")
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			got := forecast.Classify(err)
			message := got.Message
			got.Message = ""
			if got != tc.want {
				t.Fatalf("classify =\n%+v\nwant\n%+v\nmessage %s", got, tc.want, message)
			}
		})
	}
}
