// Command gowx prints the National Weather Service forecast for a US ZIP code.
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
	cfg, err := parseArgs(os.Args[1:])
	if err != nil {
		// Flag errors, including -h, are already printed with the usage
		// text. -h exits 0, matching flag.Parse. Any other flag error
		// exits 2. Messages from parseArgs itself get the gowx: prefix.
		var ferr flagError
		if errors.As(err, &ferr) {
			if errors.Is(err, flag.ErrHelp) {
				os.Exit(0)
			}
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "gowx: %v\n", err)
		os.Exit(1)
	}
	if err := run(cfg.zip, cfg.hourly); err != nil {
		fmt.Fprintf(os.Stderr, "gowx: %v\n", err)
		os.Exit(1)
	}
}

// config is the command line, ready to run.
// An empty zip means gowx should ask for one.
type config struct {
	zip    string
	hourly bool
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
	hourly := fs.Bool("hourly", false, "print the hourly forecast instead of the daily summary")
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintf(out, "Usage: gowx [-hourly] [-zip ZIP] [ZIP]\n\n")
		fmt.Fprintf(out, "Show the National Weather Service forecast for a US ZIP code.\n")
		fmt.Fprintf(out, "With no ZIP, gowx asks for one.\n")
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

	if *zipFlag != "" && len(positionals) > 0 {
		return config{}, errors.New("pass the ZIP with -zip or as an argument, not both")
	}
	if len(positionals) > 1 {
		return config{}, errors.New("too many arguments")
	}
	zip := *zipFlag
	if zip == "" && len(positionals) == 1 {
		zip = positionals[0]
	}
	return config{zip: zip, hourly: *hourly}, nil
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

func run(zip string, hourly bool) error {
	zip = strings.TrimSpace(zip)

	var err error
	if zip == "" {
		fmt.Fprint(os.Stderr, "Enter a US ZIP code: ")
		zip, err = readZIP(os.Stdin)
		if err != nil {
			return err
		}
	}
	zip, err = normalizeZIP(zip)
	if err != nil {
		return err
	}

	// NotifyContext cancels ctx on Ctrl-C. Requests use ctx, so the
	// in-flight call stops instead of waiting out the client timeout.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	svc := newService()
	lat, lon, display, err := svc.geocode(ctx, zip)
	if err != nil {
		return err
	}
	meta, err := svc.points(ctx, lat, lon)
	if err != nil {
		return err
	}
	name := meta.name
	if name == "" {
		name = display
	}
	if name == "" {
		name = "ZIP " + zip
	}

	forecastURL := meta.forecast
	if hourly {
		if meta.hourly == "" {
			return fmt.Errorf("points %s,%s: response missing hourly forecast URL", lat, lon)
		}
		forecastURL = meta.hourly
	}
	periods, err := svc.forecast(ctx, forecastURL)
	if err != nil {
		return err
	}
	alerts, err := svc.alerts(ctx, lat, lon)
	if err != nil {
		return err
	}

	writeReport(os.Stdout, report{
		name:    name,
		lat:     lat,
		lon:     lon,
		periods: periods,
		alerts:  alerts,
		hourly:  hourly,
	})
	return nil
}

// normalizeZIP accepts 50583 and 50583-1234. Nominatim's postalcode
// query wants the 5-digit code, so a ZIP+4 suffix is dropped.
func normalizeZIP(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) == 10 && s[5] == '-' {
		if !digits(s[:5]) || !digits(s[6:]) {
			return "", fmt.Errorf("ZIP must be 5 digits (or ZIP+4), got %q", s)
		}
		return s[:5], nil
	}
	if len(s) != 5 || !digits(s) {
		return "", fmt.Errorf("ZIP must be 5 digits (or ZIP+4), got %q", s)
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
			return "", fmt.Errorf("read ZIP: %w", err)
		}
		return "", errors.New("no ZIP entered")
	}
	return strings.TrimSpace(sc.Text()), nil
}
