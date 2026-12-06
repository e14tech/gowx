package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
)

// Sentinel errors classify a failure without parsing its text.
// The text a person sees stays on opError; errors.Is still finds these.
var (
	errInvalidArgs       = errors.New("invalid args")
	errInvalidZIP        = errors.New("invalid zip")
	errMissingZIP        = errors.New("missing zip")
	errGeocodeNotFound   = errors.New("geocode not found")
	errGeocodeFailed     = errors.New("geocode failed")
	errNWSPointsFailed   = errors.New("nws points failed")
	errNWSForecastFailed = errors.New("nws forecast failed")
	errNWSAlertsFailed   = errors.New("nws alerts failed")
	// errMarineForecast is the NWS 404 titled "Marine Forecast Not Supported".
	// The point is over water. gowx does not fetch a marine forecast.
	errMarineForecast = errors.New("marine forecast")
	errInternal       = errors.New("internal")
)

const (
	serviceNominatim = "nominatim"
	serviceNWS       = "nws"

	codeInvalidArgs       = "invalid_args"
	codeInvalidZIP        = "invalid_zip"
	codeMissingZIP        = "missing_zip"
	codeGeocodeNotFound   = "geocode_not_found"
	codeGeocodeFailed     = "geocode_failed"
	codeNWSPointsFailed   = "nws_points_failed"
	codeNWSForecastFailed = "nws_forecast_failed"
	codeNWSAlertsFailed   = "nws_alerts_failed"
	codeMarineForecast    = "marine_forecast"
	codeTimeout           = "timeout"
	codeCanceled          = "canceled"
	codeInternal          = "internal"
)

// statusError is an HTTP response that was not 200.
// The text matches the old "HTTP %d: body" line so text mode stays the same.
// title is set when the body is a problem document (NWS sends one).
// "Marine Forecast Not Supported" is the title that means the point is over water.
type statusError struct {
	status int
	body   string
	title  string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.status, e.body)
}

// opError is a failure with a stable code. Error returns msg, which is the
// same sentence text mode already printed. Unwrap exposes the sentinel and
// the cause so errors.Is and errors.As can see both.
type opError struct {
	msg     string
	code    error
	service string
	input   string
	err     error
}

func opErr(code error, service, input, msg string, cause error) error {
	return &opError{msg: msg, code: code, service: service, input: input, err: cause}
}

func (e *opError) Error() string { return e.msg }

func (e *opError) Unwrap() []error {
	if e.err == nil {
		return []error{e.code}
	}
	return []error{e.code, e.err}
}

// withInput records the ZIP on an existing opError without changing its text.
func withInput(zip string, err error) error {
	if err == nil || zip == "" {
		return err
	}
	var oe *opError
	if errors.As(err, &oe) {
		if oe.input == "" {
			oe.input = zip
		}
		return err
	}
	return opErr(errInternal, "", zip, err.Error(), err)
}

func joinInput(first string, rest []string) string {
	parts := make([]string, 0, 1+len(rest))
	if strings.TrimSpace(first) != "" {
		parts = append(parts, strings.TrimSpace(first))
	}
	for _, r := range rest {
		if strings.TrimSpace(r) != "" {
			parts = append(parts, strings.TrimSpace(r))
		}
	}
	return strings.Join(parts, " ")
}

// errorInfo is the object under "error" in -json mode.
type errorInfo struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Hint       string `json:"hint"`
	Retryable  bool   `json:"retryable"`
	Input      string `json:"input,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Service    string `json:"service,omitempty"`
}

// classify labels err for -json. Timeouts, HTTP 429, and 5xx are retryable.
// Canceled and timeouts win over the operation code, because that is what
// stopped the call.
func classify(err error) errorInfo {
	if err == nil {
		err = errInternal
	}
	info := errorInfo{Message: err.Error()}

	var oe *opError
	if errors.As(err, &oe) {
		info.Input = oe.input
		info.Service = oe.service
	}
	var se *statusError
	if errors.As(err, &se) {
		info.HTTPStatus = se.status
	}

	switch {
	case isTimeout(err):
		info.Code = codeTimeout
	case errors.Is(err, context.Canceled):
		info.Code = codeCanceled
	case errors.Is(err, errInvalidArgs):
		info.Code = codeInvalidArgs
	case errors.Is(err, errInvalidZIP):
		info.Code = codeInvalidZIP
	case errors.Is(err, errMissingZIP):
		info.Code = codeMissingZIP
	case errors.Is(err, errGeocodeNotFound):
		info.Code = codeGeocodeNotFound
	case errors.Is(err, errGeocodeFailed):
		info.Code = codeGeocodeFailed
	case errors.Is(err, errNWSPointsFailed):
		info.Code = codeNWSPointsFailed
	case errors.Is(err, errNWSForecastFailed):
		info.Code = codeNWSForecastFailed
	case errors.Is(err, errNWSAlertsFailed):
		info.Code = codeNWSAlertsFailed
	case errors.Is(err, errMarineForecast):
		info.Code = codeMarineForecast
	default:
		info.Code = codeInternal
	}

	info.Retryable = info.Code == codeTimeout ||
		info.HTTPStatus == http.StatusTooManyRequests ||
		info.HTTPStatus >= 500
	info.Hint = hintFor(info.Code, info.Retryable)
	return info
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return false
}

func hintFor(code string, retryable bool) string {
	switch code {
	case codeInvalidArgs:
		return "Pass one ZIP, or pass -city and -state together. -state is a 2-letter code or DC."
	case codeInvalidZIP, codeMissingZIP:
		return "Ask for a 5-digit US ZIP code."
	case codeGeocodeNotFound:
		return "Ask for a different US ZIP, or a city and state."
	case codeMarineForecast:
		return "There is no land forecast for that point. Try -city and -state."
	case codeCanceled:
		return "The request was canceled. Ask again if you still want the forecast."
	case codeTimeout:
		return "The weather service timed out. Try again."
	case codeGeocodeFailed, codeNWSPointsFailed, codeNWSForecastFailed, codeNWSAlertsFailed:
		if retryable {
			return "The weather service had a temporary problem. Try again."
		}
		return "The weather service could not look up that place. Try a different ZIP code."
	default:
		if retryable {
			return "Try again."
		}
		return "Something unexpected went wrong. Try again."
	}
}

// writeJSONError writes one error object for -json mode.
func writeJSONError(w io.Writer, err error) {
	_ = json.NewEncoder(w).Encode(struct {
		Error errorInfo `json:"error"`
	}{Error: classify(err)})
}
