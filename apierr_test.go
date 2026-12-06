package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClassifyError(t *testing.T) {
	_, twoZips := parseArgs([]string{"51501", "50583"})
	_, bothForms := parseArgs([]string{"-zip", "51501", "50583"})
	_, badZIP := normalizeZIP("abcde")

	ctxCancel, cancel := context.WithCancel(context.Background())
	cancel()
	canceledSvc := &service{
		client:    &http.Client{Transport: rejectTransport{t: t}},
		nominatim: "http://nominatim.test",
		nws:       "http://weather.test",
		attempts:  1,
		userAgent: "gowx-test",
	}
	_, _, _, canceledErr := canceledSvc.geocode(ctxCancel, location{zip: "50583"})

	ctxDeadline, stop := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer stop()
	_, _, _, deadlineErr := canceledSvc.geocode(ctxDeadline, location{zip: "50583"})

	timeoutSvc := &service{
		client:    &http.Client{Transport: timeoutTransport{}},
		nominatim: "http://nominatim.test",
		attempts:  1,
		userAgent: "gowx-test",
	}
	_, _, _, timeoutErr := timeoutSvc.geocode(context.Background(), location{zip: "50583"})

	tests := []struct {
		name string
		err  error
		want errorInfo
		omit []string
	}{
		{
			name: "two zips",
			err:  twoZips,
			want: errorInfo{
				Code: codeInvalidArgs, Hint: hintFor(codeInvalidArgs, false),
				Input: "51501 50583",
			},
			omit: []string{"httpStatus", "service"},
		},
		{
			name: "zip flag and positional",
			err:  bothForms,
			want: errorInfo{
				Code: codeInvalidArgs, Hint: hintFor(codeInvalidArgs, false),
				Input: "51501 50583",
			},
			omit: []string{"httpStatus", "service"},
		},
		{
			name: "invalid zip",
			err:  badZIP,
			want: errorInfo{
				Code: codeInvalidZIP, Hint: "Ask for a 5-digit US ZIP code.",
				Input: "abcde",
			},
			omit: []string{"httpStatus", "service"},
		},
		{
			name: "missing zip",
			err:  opErr(errMissingZIP, "", "", "ZIP is required", nil),
			want: errorInfo{
				Code: codeMissingZIP, Hint: "Ask for a 5-digit US ZIP code.",
			},
			omit: []string{"httpStatus", "service", "input"},
		},
		{
			name: "geocode not found",
			err:  opErr(errGeocodeNotFound, serviceNominatim, "00000", "no location for ZIP 00000", nil),
			want: errorInfo{
				Code: codeGeocodeNotFound, Service: serviceNominatim, Input: "00000",
				Hint: "Ask for a different US ZIP, or a city and state.",
			},
			omit: []string{"httpStatus"},
		},
		{
			name: "points missing forecast url",
			err:  opErr(errNWSPointsFailed, serviceNWS, "50583", "points 42.4171,-94.9960: response missing forecast URL", nil),
			want: errorInfo{
				Code: codeNWSPointsFailed, Service: serviceNWS, Input: "50583",
				Hint: hintFor(codeNWSPointsFailed, false),
			},
			omit: []string{"httpStatus"},
		},
		{
			name: "forecast 500",
			err: opErr(errNWSForecastFailed, serviceNWS, "50583",
				"forecast: GET http://weather.test: HTTP 500: temporary",
				&statusError{status: 500, body: "temporary"}),
			want: errorInfo{
				Code: codeNWSForecastFailed, Service: serviceNWS, Input: "50583",
				HTTPStatus: 500, Retryable: true,
				Hint: hintFor(codeNWSForecastFailed, true),
			},
		},
		{
			name: "alerts 404",
			err: opErr(errNWSAlertsFailed, serviceNWS, "50583",
				"alerts: GET http://weather.test: HTTP 404: missing",
				&statusError{status: 404, body: "missing"}),
			want: errorInfo{
				Code: codeNWSAlertsFailed, Service: serviceNWS, Input: "50583",
				HTTPStatus: 404, Hint: hintFor(codeNWSAlertsFailed, false),
			},
			omit: []string{},
		},
		{
			name: "marine forecast 404",
			err: opErr(errMarineForecast, serviceNWS, "99762",
				"no land forecast for that point; try -city and -state",
				&statusError{status: 404, title: "Marine Forecast Not Supported", body: `{"title":"Marine Forecast Not Supported"}`}),
			want: errorInfo{
				Code: codeMarineForecast, Service: serviceNWS, Input: "99762",
				HTTPStatus: 404, Hint: hintFor(codeMarineForecast, false),
			},
		},
		{
			name: "geocode 429",
			err: opErr(errGeocodeFailed, serviceNominatim, "50583",
				"geocode 50583: GET http://nominatim.test: HTTP 429: slow down",
				&statusError{status: 429, body: "slow down"}),
			want: errorInfo{
				Code: codeGeocodeFailed, Service: serviceNominatim, Input: "50583",
				HTTPStatus: 429, Retryable: true,
				Hint: hintFor(codeGeocodeFailed, true),
			},
		},
		{
			name: "canceled",
			err:  canceledErr,
			want: errorInfo{
				Code: codeCanceled, Service: serviceNominatim, Input: "50583",
				Hint: hintFor(codeCanceled, false),
			},
			omit: []string{"httpStatus"},
		},
		{
			name: "deadline",
			err:  deadlineErr,
			want: errorInfo{
				Code: codeTimeout, Service: serviceNominatim, Input: "50583",
				Retryable: true, Hint: hintFor(codeTimeout, true),
			},
			omit: []string{"httpStatus"},
		},
		{
			name: "client timeout",
			err:  timeoutErr,
			want: errorInfo{
				Code: codeTimeout, Service: serviceNominatim, Input: "50583",
				Retryable: true, Hint: hintFor(codeTimeout, true),
			},
			omit: []string{"httpStatus"},
		},
		{
			name: "internal",
			err:  errors.New("boom"),
			want: errorInfo{
				Code: codeInternal, Hint: hintFor(codeInternal, false),
			},
			omit: []string{"httpStatus", "service", "input"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil {
				t.Fatal("setup produced no error")
			}
			got, raw := decodeJSONError(t, tc.err)
			want := tc.want
			want.Message = tc.err.Error()
			if got != want {
				t.Fatalf("classify =\n%+v\nwant\n%+v", got, want)
			}
			for _, key := range tc.omit {
				if _, ok := raw[key]; ok {
					t.Errorf("JSON should omit %s: %v", key, raw)
				}
			}
			if tc.want.HTTPStatus != 0 {
				if raw["httpStatus"] == nil {
					t.Error("JSON missing httpStatus")
				}
			}
		})
	}

	if !errors.Is(badZIP, errInvalidZIP) {
		t.Fatal("invalid ZIP is not the sentinel")
	}
	if !errors.Is(canceledErr, context.Canceled) {
		t.Fatal("cancel was not context.Canceled")
	}
	if !errors.Is(deadlineErr, context.DeadlineExceeded) {
		t.Fatal("deadline was not context.DeadlineExceeded")
	}
}

func TestClassifyHTTPErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		payload string
		call    string
		want    errorInfo
	}{
		{
			name: "geocode 404", status: 404, call: "geocode",
			want: errorInfo{Code: codeGeocodeFailed, Service: serviceNominatim, Input: "50583", HTTPStatus: 404, Hint: hintFor(codeGeocodeFailed, false)},
		},
		{
			name: "geocode 429", status: 429, call: "geocode",
			want: errorInfo{Code: codeGeocodeFailed, Service: serviceNominatim, Input: "50583", HTTPStatus: 429, Retryable: true, Hint: hintFor(codeGeocodeFailed, true)},
		},
		{
			name: "geocode 500", status: 500, call: "geocode",
			want: errorInfo{Code: codeGeocodeFailed, Service: serviceNominatim, Input: "50583", HTTPStatus: 500, Retryable: true, Hint: hintFor(codeGeocodeFailed, true)},
		},
		{
			name: "geocode empty", status: 200, payload: "[]", call: "geocode",
			want: errorInfo{Code: codeGeocodeNotFound, Service: serviceNominatim, Input: "50583", Hint: "Ask for a different US ZIP, or a city and state."},
		},
		{
			name: "points 502", status: 502, call: "points",
			want: errorInfo{Code: codeNWSPointsFailed, Service: serviceNWS, HTTPStatus: 502, Retryable: true, Hint: hintFor(codeNWSPointsFailed, true)},
		},
		{
			name: "forecast 400", status: 400, call: "forecast",
			want: errorInfo{Code: codeNWSForecastFailed, Service: serviceNWS, HTTPStatus: 400, Hint: hintFor(codeNWSForecastFailed, false)},
		},
		{
			name: "alerts 503", status: 503, call: "alerts",
			want: errorInfo{Code: codeNWSAlertsFailed, Service: serviceNWS, HTTPStatus: 503, Retryable: true, Hint: hintFor(codeNWSAlertsFailed, true)},
		},
		{
			name: "points missing forecast", status: 200, payload: `{"properties":{}}`, call: "points",
			want: errorInfo{Code: codeNWSPointsFailed, Service: serviceNWS, Hint: hintFor(codeNWSPointsFailed, false)},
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
			svc.attempts = 1
			ctx := context.Background()
			var err error
			switch tc.call {
			case "geocode":
				_, _, _, err = svc.geocode(ctx, location{zip: "50583"})
			case "points":
				_, err = svc.points(ctx, "42.4171", "-94.9960")
			case "forecast":
				_, err = svc.forecast(ctx, srv.URL+"/forecast")
			case "alerts":
				_, err = svc.alerts(ctx, "42.4171", "-94.9960")
			default:
				t.Fatalf("unknown call %q", tc.call)
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			got, raw := decodeJSONError(t, err)
			message := got.Message
			got.Message = ""
			if got != tc.want {
				t.Fatalf("classify =\n%+v\nwant\n%+v\nmessage %s", got, tc.want, message)
			}
			if message != err.Error() {
				t.Fatalf("message = %q, want full error %q", message, err.Error())
			}
			if tc.want.HTTPStatus == 0 {
				if _, ok := raw["httpStatus"]; ok {
					t.Errorf("JSON should omit httpStatus: %v", raw)
				}
			} else if raw["httpStatus"] == nil {
				t.Error("JSON missing httpStatus")
			}
		})
	}
}

func decodeJSONError(t *testing.T, err error) (errorInfo, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	writeJSONError(&buf, err)
	var body struct {
		Error errorInfo `json:"error"`
	}
	if e := json.Unmarshal(buf.Bytes(), &body); e != nil {
		t.Fatalf("unmarshal %s: %v", buf.String(), e)
	}
	var root map[string]any
	if e := json.Unmarshal(buf.Bytes(), &root); e != nil {
		t.Fatal(e)
	}
	obj, _ := root["error"].(map[string]any)
	if obj == nil {
		t.Fatalf("error is not an object: %s", buf.String())
	}
	for _, key := range []string{"code", "message", "hint", "retryable"} {
		if _, ok := obj[key]; !ok {
			t.Errorf("JSON missing %s: %s", key, buf.String())
		}
	}
	return body.Error, obj
}

type timeoutTransport struct{}

func (timeoutTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &net.DNSError{Err: "i/o timeout", Name: r.URL.Host, IsTimeout: true}
}
