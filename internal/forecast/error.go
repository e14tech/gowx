package forecast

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
var (
	ErrInvalidArgs       = errors.New("invalid args")
	ErrInvalidZIP        = errors.New("invalid zip")
	ErrMissingZIP        = errors.New("missing zip")
	ErrGeocodeNotFound   = errors.New("geocode not found")
	ErrGeocodeFailed     = errors.New("geocode failed")
	ErrNWSPointsFailed   = errors.New("nws points failed")
	ErrNWSForecastFailed = errors.New("nws forecast failed")
	ErrNWSAlertsFailed   = errors.New("nws alerts failed")
	// ErrMarineForecast is the NWS 404 titled "Marine Forecast Not Supported".
	ErrMarineForecast   = errors.New("marine forecast")
	ErrInternal         = errors.New("internal")
	ErrMissingCountry   = errors.New("missing country")
	ErrInvalidCountry   = errors.New("invalid country")
	ErrProviderNotFound = errors.New("provider not found")
	ErrProviderFailed   = errors.New("provider failed")
	ErrMissingLocation  = errors.New("missing location")
)

const (
	ServiceNominatim = "nominatim"
	ServiceNWS       = "nws"

	CodeInvalidArgs       = "invalid_args"
	CodeInvalidZIP        = "invalid_zip"
	CodeMissingZIP        = "missing_zip"
	CodeGeocodeNotFound   = "geocode_not_found"
	CodeGeocodeFailed     = "geocode_failed"
	CodeNWSPointsFailed   = "nws_points_failed"
	CodeNWSForecastFailed = "nws_forecast_failed"
	CodeNWSAlertsFailed   = "nws_alerts_failed"
	CodeMarineForecast    = "marine_forecast"
	CodeTimeout           = "timeout"
	CodeCanceled          = "canceled"
	CodeInternal          = "internal"
	CodeMissingCountry    = "missing_country"
	CodeInvalidCountry    = "invalid_country"
	CodeProviderNotFound  = "provider_not_found"
	CodeProviderFailed    = "provider_failed"
	CodeMissingLocation   = "missing_location"
)

// StatusError is an HTTP response that was not 200.
type StatusError struct {
	Status int
	Body   string
	Title  string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body)
}

// OpError is a failure with a stable code. Error returns Msg, which is the
// same sentence text mode already printed.
type OpError struct {
	Msg     string
	Code    error
	Service string
	Input   string
	Err     error
}

func OpErr(code error, service, input, msg string, cause error) error {
	return &OpError{Msg: msg, Code: code, Service: service, Input: input, Err: cause}
}

func (e *OpError) Error() string { return e.Msg }

func (e *OpError) Unwrap() []error {
	if e.Err == nil {
		return []error{e.Code}
	}
	return []error{e.Code, e.Err}
}

// RemoteError is a structured error returned by a wx-<cc> provider.
// Classify passes Info through unchanged so gowx -json matches the provider.
type RemoteError struct {
	Info ErrorInfo
}

func (e *RemoteError) Error() string {
	if e.Info.Message != "" {
		return e.Info.Message
	}
	return "provider returned an error"
}

// WithInput records the place on an existing OpError without changing its text.
func WithInput(place string, err error) error {
	if err == nil || place == "" {
		return err
	}
	var oe *OpError
	if errors.As(err, &oe) {
		if oe.Input == "" {
			oe.Input = place
		}
		return err
	}
	var re *RemoteError
	if errors.As(err, &re) {
		if re.Info.Input == "" {
			re.Info.Input = place
		}
		return err
	}
	return OpErr(ErrInternal, "", place, err.Error(), err)
}

func JoinInput(first string, rest []string) string {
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

// ErrorInfo is the object under "error" in JSON mode.
type ErrorInfo struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Hint       string `json:"hint"`
	Retryable  bool   `json:"retryable"`
	Input      string `json:"input,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Service    string `json:"service,omitempty"`
}

// Envelope is the JSON error object written on failure.
type Envelope struct {
	Error ErrorInfo `json:"error"`
}

// Classify labels err for JSON. Timeouts, HTTP 429, and 5xx are retryable.
func Classify(err error) ErrorInfo {
	if err == nil {
		err = ErrInternal
	}

	var re *RemoteError
	if errors.As(err, &re) {
		info := re.Info
		if info.Message == "" {
			info.Message = re.Error()
		}
		if info.Code == "" {
			info.Code = CodeProviderFailed
		}
		if info.Hint == "" {
			info.Hint = HintFor(info.Code, info.Retryable)
		}
		return info
	}

	info := ErrorInfo{Message: err.Error()}

	var oe *OpError
	if errors.As(err, &oe) {
		info.Input = oe.Input
		info.Service = oe.Service
	}
	var se *StatusError
	if errors.As(err, &se) {
		info.HTTPStatus = se.Status
	}

	switch {
	case isTimeout(err):
		info.Code = CodeTimeout
	case errors.Is(err, context.Canceled):
		info.Code = CodeCanceled
	case errors.Is(err, ErrInvalidArgs):
		info.Code = CodeInvalidArgs
	case errors.Is(err, ErrInvalidZIP):
		info.Code = CodeInvalidZIP
	case errors.Is(err, ErrMissingZIP):
		info.Code = CodeMissingZIP
	case errors.Is(err, ErrGeocodeNotFound):
		info.Code = CodeGeocodeNotFound
	case errors.Is(err, ErrGeocodeFailed):
		info.Code = CodeGeocodeFailed
	case errors.Is(err, ErrNWSPointsFailed):
		info.Code = CodeNWSPointsFailed
	case errors.Is(err, ErrNWSForecastFailed):
		info.Code = CodeNWSForecastFailed
	case errors.Is(err, ErrNWSAlertsFailed):
		info.Code = CodeNWSAlertsFailed
	case errors.Is(err, ErrMarineForecast):
		info.Code = CodeMarineForecast
	case errors.Is(err, ErrMissingCountry):
		info.Code = CodeMissingCountry
	case errors.Is(err, ErrInvalidCountry):
		info.Code = CodeInvalidCountry
	case errors.Is(err, ErrProviderNotFound):
		info.Code = CodeProviderNotFound
	case errors.Is(err, ErrProviderFailed):
		info.Code = CodeProviderFailed
	case errors.Is(err, ErrMissingLocation):
		info.Code = CodeMissingLocation
	default:
		info.Code = CodeInternal
	}

	info.Retryable = info.Code == CodeTimeout ||
		info.HTTPStatus == http.StatusTooManyRequests ||
		info.HTTPStatus >= 500
	info.Hint = HintFor(info.Code, info.Retryable)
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

// HintFor is the short hint a chatbot can relay for code.
func HintFor(code string, retryable bool) string {
	switch code {
	case CodeInvalidArgs:
		return "Pass one ZIP, or pass -city and -state together. -state is a 2-letter code or DC."
	case CodeInvalidZIP, CodeMissingZIP:
		return "Ask for a 5-digit US ZIP code."
	case CodeGeocodeNotFound:
		return "Ask for a different US ZIP, or a city and state."
	case CodeMarineForecast:
		return "There is no land forecast for that point. Try -city and -state."
	case CodeCanceled:
		return "The request was canceled. Ask again if you still want the forecast."
	case CodeTimeout:
		return "The weather service timed out. Try again."
	case CodeGeocodeFailed, CodeNWSPointsFailed, CodeNWSForecastFailed, CodeNWSAlertsFailed:
		if retryable {
			return "The weather service had a temporary problem. Try again."
		}
		return "The weather service could not look up that place. Try a different ZIP code."
	case CodeMissingCountry:
		return "Pass -country with a two-letter code such as us. Run gowx -list to see installed providers."
	case CodeInvalidCountry:
		return "Country must be exactly two lowercase letters a-z, for example us."
	case CodeProviderNotFound:
		return "Install the matching wx-<cc> provider on PATH, or pick a country from gowx -list."
	case CodeProviderFailed:
		return "The weather provider failed. Check the error details and try again."
	case CodeMissingLocation:
		return "Pass a location, or -city and -state, for the selected country."
	default:
		if retryable {
			return "Try again."
		}
		return "Something unexpected went wrong. Try again."
	}
}

// WriteJSONError writes one error object for JSON mode.
func WriteJSONError(w io.Writer, err error) {
	_ = json.NewEncoder(w).Encode(Envelope{Error: Classify(err)})
}

// ParseErrorJSON reports whether b is a structured provider error object.
func ParseErrorJSON(b []byte) (ErrorInfo, bool) {
	var env Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		return ErrorInfo{}, false
	}
	if env.Error.Code == "" && env.Error.Message == "" {
		return ErrorInfo{}, false
	}
	return env.Error, true
}
