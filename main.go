// Command gowx prints the National Weather Service forecast for a US ZIP
// code, or for a city and state.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil))
}

// runCLI parses args and prints a forecast. It returns the process exit
// code so tests can check a failure without os.Exit stopping the test.
// svc is the HTTP setup. nil uses the real Nominatim and NWS hosts.
// Tests pass a service pointed at httptest.
//
// Flag errors, including -h, are already printed with the usage text.
// -h exits 0, matching flag.Parse. Any other flag error exits 2.
// Messages from parseArgs itself go through writeFailure, which prints
// JSON when -json was set and the gowx: line otherwise.
func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer, svc *service) int {
	cfg, err := parseArgs(args)
	if err != nil {
		var ferr flagError
		if errors.As(err, &ferr) {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		writeFailure(cfg.json, err, stdout, stderr)
		return 1
	}
	if svc == nil {
		svc = newService()
	}
	if err := runService(cfg, svc, stdin, stdout); err != nil {
		writeFailure(cfg.json, err, stdout, stderr)
		return 1
	}
	return 0
}

// writeFailure reports a problem. -json prints a structured error object on
// stdout and does not add the gowx: prefix. Text mode keeps that prefix on stderr.
func writeFailure(jsonMode bool, err error, stdout, stderr io.Writer) {
	if jsonMode {
		writeJSONError(stdout, err)
		return
	}
	fmt.Fprintf(stderr, "gowx: %v\n", err)
}

// config is the command line, ready to run.
// An empty zip means gowx should ask for one, unless json is set
// or a city and state were given.
type config struct {
	zip    string
	city   string
	state  string
	hourly bool
	json   bool
}

// flagError is a flag-package failure that has already been printed
// (the error line and the usage text). -h is flag.ErrHelp underneath.
type flagError struct{ err error }

func (e flagError) Error() string { return e.err.Error() }
func (e flagError) Unwrap() error { return e.err }

// parseArgs parses flags and an optional ZIP from args.
// Flags may appear before or after the ZIP. "--" stops flag parsing.
// Two ZIPs, or -zip together with a positional ZIP, are errors.
func parseArgs(args []string) (config, error) {
	// ContinueOnError prints problems and returns them, instead of exiting,
	// so tests can call this and main can choose the exit code.
	fs := flag.NewFlagSet("gowx", flag.ContinueOnError)
	zipFlag := fs.String("zip", "", "US ZIP code")
	cityFlag := fs.String("city", "", "US city name; requires -state")
	stateFlag := fs.String("state", "", "2-letter US state or DC; requires -city")
	hourly := fs.Bool("hourly", false, "print the hourly forecast instead of the daily summary")
	asJSON := fs.Bool("json", false, "print the forecast as JSON instead of the text report")
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintf(out, "Usage: gowx [-hourly] [-json] [-zip ZIP] [ZIP]\n")
		fmt.Fprintf(out, "       gowx [-hourly] [-json] -city CITY -state ST\n\n")
		fmt.Fprintf(out, "Show the National Weather Service forecast for a US ZIP code,\n")
		fmt.Fprintf(out, "or for a city and state.\n")
		fmt.Fprintf(out, "With no place, gowx asks for a ZIP. -json does not ask; it requires a ZIP, or -city and -state.\n")
		fmt.Fprintf(out, "Flags can come before or after the ZIP. \"--\" stops flag parsing.\n\n")
		fs.PrintDefaults()
	}

	// Pull "--" out first. Anything after it stays positional, even if
	// it looks like a flag. The loop below then never sees it.
	toParse, afterTerminator := splitAtTerminator(fs, args)

	// The flag package stops at the first argument that is not a flag.
	// In "51501 -hourly" that leftover is the ZIP and the flag after it.
	// Save the ZIP, then parse again so the later flag still counts.
	var positionals []string
	for {
		if err := fs.Parse(toParse); err != nil {
			return config{}, flagError{err: err}
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positionals = append(positionals, rest[0])
		toParse = rest[1:]
	}
	positionals = append(positionals, afterTerminator...)

	// Keep the flags on the config even when the place is wrong, so -json
	// can print a structured error instead of the text-mode line.
	//
	// City and state are checked here, after the parse loop, not inside
	// a flag's Set method. Flags may appear in any order, so -json might
	// be the last argument. The loop has already seen it by this point.
	city := strings.TrimSpace(*cityFlag)
	state := strings.TrimSpace(*stateFlag)
	cfg := config{hourly: *hourly, json: *asJSON, city: city, state: state}
	if *zipFlag != "" && len(positionals) > 0 {
		cfg.zip = *zipFlag
		return cfg, opErr(errInvalidArgs, "", joinInput(*zipFlag, positionals), "pass the ZIP with -zip or as an argument, not both", nil)
	}
	if len(positionals) > 1 {
		return cfg, opErr(errInvalidArgs, "", strings.Join(positionals, " "), "too many arguments", nil)
	}
	cfg.zip = *zipFlag
	if cfg.zip == "" && len(positionals) == 1 {
		cfg.zip = positionals[0]
	}
	return checkPlace(cfg)
}

// checkPlace applies the city/state rules. A ZIP-only command skips them.
// -city and -state are a pair. That pair cannot be combined with a ZIP.
// -state must be a 2-letter code or DC. The check is case-insensitive.
func checkPlace(cfg config) (config, error) {
	city, state := cfg.city, cfg.state
	// One side is set and the other is blank. They have to be passed together.
	if (city == "") != (state == "") {
		return cfg, opErr(errInvalidArgs, "", joinInput(cfg.zip, []string{city, state}), "pass -city and -state together", nil)
	}
	if city != "" && cfg.zip != "" {
		return cfg, opErr(errInvalidArgs, "", joinInput(cfg.zip, []string{city, state}), "pass a ZIP or -city and -state, not both", nil)
	}
	if city == "" {
		return cfg, nil
	}
	code := strings.ToUpper(state)
	if _, ok := usStateCodes[code]; !ok {
		return cfg, opErr(errInvalidArgs, "", joinInput(city, []string{state}), fmt.Sprintf("state must be a 2-letter US state or DC, got %q", state), nil)
	}
	cfg.state = code
	return cfg, nil
}

// usStateCodes is the 50 states plus DC. Nominatim's state parameter
// accepts the 2-letter code, so "IA" does not need to become "Iowa".
// The empty struct is a set: the value is unused, and the key is the code.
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

// splitAtTerminator splits args at a "--" that ends flag parsing.
// A "--" that is the value of a flag (gowx -zip --) is not a terminator,
// which is how the standard flag package treats it.
func splitAtTerminator(fs *flag.FlagSet, args []string) (before, after []string) {
	expectValue := false
	for i, a := range args {
		if expectValue {
			expectValue = false
			continue
		}
		if a == "--" {
			return args[:i], args[i+1:]
		}
		expectValue = takesValue(fs, a)
	}
	return args, nil
}

// takesValue reports whether token is a non-boolean flag that reads the
// next argument, such as -zip 51501. -hourly does not, and -zip=51501
// already contains its value.
func takesValue(fs *flag.FlagSet, token string) bool {
	name, inline := flagName(token)
	if name == "" || inline {
		return false
	}
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	// Boolean flags implement IsBoolFlag. The flag package uses the same
	// check to decide that -hourly does not consume the next argument.
	if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
		return false
	}
	return true
}

// flagName extracts the name from -name, --name, or -name=value.
// inline is true when "=value" is attached. Non-flags, including "--"
// and "-", return an empty name.
func flagName(token string) (name string, inline bool) {
	if len(token) < 2 || token[0] != '-' {
		return "", false
	}
	if strings.HasPrefix(token, "--") {
		name = token[2:]
	} else {
		name = token[1:]
	}
	if name == "" || name[0] == '-' || name[0] == '=' {
		return "", false
	}
	if before, _, ok := strings.Cut(name, "="); ok {
		return before, true
	}
	return name, false
}

func runService(cfg config, svc *service, stdin io.Reader, stdout io.Writer) error {
	loc, err := locationFrom(cfg, stdin)
	if err != nil {
		return err
	}

	// NotifyContext cancels ctx on Ctrl-C. Requests use ctx, so the
	// in-flight call stops instead of waiting out the client timeout.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	lat, lon, display, err := svc.geocode(ctx, loc)
	if err != nil {
		return withInput(loc.label(), err)
	}
	meta, err := svc.points(ctx, lat, lon)
	if err != nil {
		return withInput(loc.label(), err)
	}
	name := meta.name
	if name == "" {
		name = display
	}
	if name == "" {
		if loc.zip != "" {
			name = "ZIP " + loc.zip
		} else {
			name = loc.label()
		}
	}

	mode := "daily"
	forecastURL := meta.forecast
	if cfg.hourly {
		if meta.hourly == "" {
			return opErr(errNWSPointsFailed, serviceNWS, loc.label(), fmt.Sprintf("points %s,%s: response missing hourly forecast URL", lat, lon), nil)
		}
		forecastURL = meta.hourly
		mode = "hourly"
	}
	periods, err := svc.forecast(ctx, forecastURL)
	if err != nil {
		return withInput(loc.label(), err)
	}
	alerts, err := svc.alerts(ctx, lat, lon)
	if err != nil {
		return withInput(loc.label(), err)
	}

	rep := Report{
		Location: name,
		Lat:      lat,
		Lon:      lon,
		Mode:     mode,
		Periods:  periods,
		Alerts:   alerts,
	}
	if cfg.json {
		return writeJSON(stdout, rep)
	}
	writeReport(stdout, rep)
	return nil
}

// locationFrom turns the command line into a ZIP or a city and state.
// City and state were already checked in parseArgs. With neither, gowx
// still asks for a ZIP, except -json, which cannot answer a prompt.
func locationFrom(cfg config, stdin io.Reader) (location, error) {
	if cfg.city != "" || cfg.state != "" {
		return location{city: cfg.city, state: cfg.state}, nil
	}
	zip := strings.TrimSpace(cfg.zip)
	var err error
	if zip == "" {
		if cfg.json {
			return location{}, opErr(errMissingZIP, "", "", "ZIP is required", nil)
		}
		fmt.Fprint(os.Stderr, "Enter a US ZIP code: ")
		zip, err = readZIP(stdin)
		if err != nil {
			return location{}, err
		}
	}
	zip, err = normalizeZIP(zip)
	if err != nil {
		return location{}, err
	}
	return location{zip: zip}, nil
}

// normalizeZIP accepts 50583 and 50583-1234. Nominatim's postalcode
// query wants the 5-digit code, so a ZIP+4 suffix is dropped.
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

func readZIP(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return "", opErr(errMissingZIP, "", "", fmt.Sprintf("read ZIP: %s", err.Error()), err)
		}
		return "", opErr(errMissingZIP, "", "", "no ZIP entered", nil)
	}
	return strings.TrimSpace(sc.Text()), nil
}

func invalidZIP(s string) error {
	return opErr(errInvalidZIP, "", s, fmt.Sprintf("ZIP must be 5 digits (or ZIP+4), got %q", s), nil)
}
