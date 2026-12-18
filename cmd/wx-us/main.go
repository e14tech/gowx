// Command wx-us is the US weather provider for gowx. It resolves a US ZIP
// or a city and state, fetches the National Weather Service forecast, and
// prints the standardized JSON contract on stdout.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/e14tech/gowx/v2/internal/cliargs"
	"github.com/e14tech/gowx/v2/internal/forecast"
	"github.com/e14tech/gowx/v2/internal/nws"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr, nil))
}

// runCLI parses args and prints JSON. svc is the HTTP setup. nil uses the
// real Nominatim and NWS hosts, unless WX_US_NOMINATIM or WX_US_NWS is set
// (those overrides exist so end-to-end tests can point at httptest).
func runCLI(args []string, stdout, stderr io.Writer, svc *nws.Service) int {
	cfg, err := parseArgs(args)
	if err != nil {
		var ferr cliargs.FlagError
		if errors.As(err, &ferr) {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		forecast.WriteJSONError(stdout, err)
		return 1
	}
	if svc == nil {
		svc = nws.NewService()
		if u := strings.TrimSpace(os.Getenv("WX_US_NOMINATIM")); u != "" {
			svc.Nominatim = u
		}
		if u := strings.TrimSpace(os.Getenv("WX_US_NWS")); u != "" {
			svc.NWS = u
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	rep, err := runService(ctx, cfg, svc)
	if err != nil {
		forecast.WriteJSONError(stdout, err)
		fmt.Fprintf(stderr, "wx-us: %v\n", err)
		return 1
	}
	if err := forecast.WriteJSON(stdout, rep); err != nil {
		forecast.WriteJSONError(stdout, forecast.OpErr(forecast.ErrInternal, "", "", err.Error(), err))
		return 1
	}
	return 0
}

type config struct {
	zip    string
	city   string
	state  string
	hourly bool
	json   bool
}

func parseArgs(args []string) (config, error) {
	fs := flag.NewFlagSet("wx-us", flag.ContinueOnError)
	zipFlag := fs.String("zip", "", "US ZIP code")
	cityFlag := fs.String("city", "", "US city name; requires -state")
	stateFlag := fs.String("state", "", "2-letter US state or DC; requires -city")
	hourly := fs.Bool("hourly", false, "return the hourly forecast instead of the daily summary")
	asJSON := fs.Bool("json", false, "accepted for the provider contract; output is always JSON")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: wx-us [-hourly] [-json] [-zip ZIP] [ZIP]\n")
		fmt.Fprintf(fs.Output(), "       wx-us [-hourly] [-json] -city CITY -state ST\n")
		fs.PrintDefaults()
	}

	positionals, err := cliargs.Parse(fs, args)
	if err != nil {
		var ferr cliargs.FlagError
		if errors.As(err, &ferr) && errors.Is(err, flag.ErrHelp) {
			return config{}, err
		}
		return config{json: true}, forecast.OpErr(forecast.ErrInvalidArgs, "", strings.Join(args, " "), err.Error(), err)
	}

	city := strings.TrimSpace(*cityFlag)
	state := strings.TrimSpace(*stateFlag)
	cfg := config{hourly: *hourly, json: *asJSON, city: city, state: state}
	if *zipFlag != "" && len(positionals) > 0 {
		cfg.zip = *zipFlag
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", forecast.JoinInput(*zipFlag, positionals), "pass the ZIP with -zip or as an argument, not both", nil)
	}
	if len(positionals) > 1 {
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", strings.Join(positionals, " "), "too many arguments", nil)
	}
	cfg.zip = *zipFlag
	if cfg.zip == "" && len(positionals) == 1 {
		cfg.zip = positionals[0]
	}
	return checkPlace(cfg)
}

func checkPlace(cfg config) (config, error) {
	city, state := cfg.city, cfg.state
	if (city == "") != (state == "") {
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", forecast.JoinInput(cfg.zip, []string{city, state}), "pass -city and -state together", nil)
	}
	if city != "" && cfg.zip != "" {
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", forecast.JoinInput(cfg.zip, []string{city, state}), "pass a ZIP or -city and -state, not both", nil)
	}
	if city == "" {
		return cfg, nil
	}
	code := strings.ToUpper(state)
	if _, ok := usStateCodes[code]; !ok {
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", forecast.JoinInput(city, []string{state}), fmt.Sprintf("state must be a 2-letter US state or DC, got %q", state), nil)
	}
	cfg.state = code
	return cfg, nil
}

var usStateCodes = map[string]struct{}{
	"AL": {}, "AK": {}, "AZ": {}, "AR": {}, "CA": {},
	"CO": {}, "CT": {}, "DE": {}, "FL": {}, "GA": {},
	"HI": {}, "ID": {}, "IL": {}, "IN": {}, "IA": {},
	"KS": {}, "KY": {}, "LA": {}, "ME": {}, "MD": {},
	"MA": {}, "MI": {}, "MN": {}, "MS": {}, "MO": {},
	"MT": {}, "NE": {}, "NV": {}, "NH": {}, "NJ": {},
	"NM": {}, "NY": {}, "NC": {}, "ND": {}, "OH": {},
	"OK": {}, "OR": {}, "PA": {}, "RI": {}, "SC": {},
	"SD": {}, "TN": {}, "TX": {}, "UT": {}, "VT": {},
	"VA": {}, "WA": {}, "WV": {}, "WI": {}, "WY": {},
	"DC": {},
}

func runService(ctx context.Context, cfg config, svc *nws.Service) (forecast.Report, error) {
	loc, err := locationFrom(cfg)
	if err != nil {
		return forecast.Report{}, err
	}
	return svc.Fetch(ctx, loc, cfg.hourly)
}

func locationFrom(cfg config) (nws.Location, error) {
	if cfg.city != "" || cfg.state != "" {
		return nws.Location{City: cfg.city, State: cfg.state}, nil
	}
	zip := strings.TrimSpace(cfg.zip)
	if zip == "" {
		return nws.Location{}, forecast.OpErr(forecast.ErrMissingZIP, "", "", "ZIP is required", nil)
	}
	zip, err := normalizeZIP(zip)
	if err != nil {
		return nws.Location{}, err
	}
	return nws.Location{ZIP: zip}, nil
}

func normalizeZIP(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) == 10 && s[5] == '-' {
		if !digits(s[:5]) || !digits(s[6:]) {
			return "", invalidZIP(s)
		}
		return s[:5], nil
	}
	if len(s) != 5 || !digits(s) {
		return "", invalidZIP(s)
	}
	return s, nil
}

func digits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

func invalidZIP(s string) error {
	return forecast.OpErr(forecast.ErrInvalidZIP, "", s, fmt.Sprintf("ZIP must be 5 digits (or ZIP+4), got %q", s), nil)
}
