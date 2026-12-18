// Command gowx prints a weather forecast by invoking a wx-<cc> provider.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/e14tech/gowx/v2/internal/cliargs"
	"github.com/e14tech/gowx/v2/internal/forecast"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil, os.Getenv("PATH")))
}

// runCLI parses args and prints a forecast. provider, when non-nil, is used
// instead of looking up wx-<cc> on PATH. pathEnv is the PATH used for -list
// and for provider lookup.
func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer, provider Provider, pathEnv string) int {
	cfg, err := parseArgs(args)
	if err != nil {
		var ferr cliargs.FlagError
		if errors.As(err, &ferr) {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		writeFailure(cfg.json, err, stdout, stderr)
		return 1
	}

	if cfg.list {
		return runList(cfg.json, stdout, pathEnv)
	}

	if err := cfg.requireCountry(pathEnv); err != nil {
		writeFailure(cfg.json, err, stdout, stderr)
		return 1
	}

	if provider == nil {
		bin := providerBinary(cfg.country)
		path, lookErr := lookPath(bin, pathEnv)
		if lookErr != nil {
			writeFailure(cfg.json, missingProviderError(bin, pathEnv), stdout, stderr)
			return 1
		}
		provider = &ExecProvider{Path: path, Name: bin}
	}

	if err := runForecast(cfg, provider, stdin, stdout); err != nil {
		writeFailure(cfg.json, err, stdout, stderr)
		return 1
	}
	return 0
}

func writeFailure(jsonMode bool, err error, stdout, stderr io.Writer) {
	if jsonMode {
		forecast.WriteJSONError(stdout, err)
		return
	}
	fmt.Fprintf(stderr, "gowx: %v\n", err)
}

type config struct {
	country string
	zip     string
	city    string
	state   string
	query   string
	hourly  bool
	json    bool
	list    bool
}

func parseArgs(args []string) (config, error) {
	fs := flag.NewFlagSet("gowx", flag.ContinueOnError)
	countryFlag := fs.String("country", "", "two-letter country code; required unless -list")
	zipFlag := fs.String("zip", "", "location ZIP or postal code; forwarded to the provider")
	cityFlag := fs.String("city", "", "city name; forwarded to the provider")
	stateFlag := fs.String("state", "", "state or region; forwarded to the provider")
	hourly := fs.Bool("hourly", false, "print the hourly forecast instead of the daily summary")
	asJSON := fs.Bool("json", false, "print the forecast as JSON instead of the text report")
	list := fs.Bool("list", false, "list wx-<cc> providers found on PATH")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usageText())
		fs.PrintDefaults()
	}

	positionals, err := cliargs.Parse(fs, args)
	if err != nil {
		return config{json: *asJSON, list: *list}, err
	}

	cfg := config{
		country: strings.TrimSpace(*countryFlag),
		hourly:  *hourly,
		json:    *asJSON,
		list:    *list,
		city:    strings.TrimSpace(*cityFlag),
		state:   strings.TrimSpace(*stateFlag),
		zip:     strings.TrimSpace(*zipFlag),
	}
	if cfg.list {
		return cfg, nil
	}
	if cfg.zip != "" && len(positionals) > 0 {
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", forecast.JoinInput(cfg.zip, positionals),
			"pass the ZIP with -zip or as an argument, not both", nil)
	}
	if len(positionals) > 1 {
		return cfg, forecast.OpErr(forecast.ErrInvalidArgs, "", strings.Join(positionals, " "), "too many arguments", nil)
	}
	if len(positionals) == 1 {
		cfg.query = positionals[0]
	}
	return cfg, nil
}

func (cfg config) requireCountry(pathEnv string) error {
	installed := ScanProviders(pathEnv)
	if cfg.country == "" {
		msg := "missing required flag -country <cc>: pass a two-letter country code such as us (v2 no longer defaults to the United States).\n" + formatInstalled(installed)
		if len(installed) == 0 {
			msg += "\nInstall a provider such as wx-us, then run: gowx -country us <location>"
		} else {
			msg += "\nExample: gowx -country " + installed[0].Code + " <location>"
		}
		return forecast.OpErr(forecast.ErrMissingCountry, "", "", msg, nil)
	}
	if !ValidCountryCode(cfg.country) {
		return forecast.OpErr(forecast.ErrInvalidCountry, "", cfg.country,
			fmt.Sprintf("invalid country code %q: -country must be exactly two lowercase ASCII letters a-z (for example us). This keeps the value from naming a path or an arbitrary binary.\n%s", cfg.country, formatInstalled(installed)), nil)
	}
	return nil
}

func missingProviderError(bin, pathEnv string) error {
	installed := ScanProviders(pathEnv)
	msg := fmt.Sprintf("provider binary %q not found on PATH. gowx looks up %s with exec.LookPath after validating -country.\n%s", bin, bin, formatInstalled(installed))
	if len(installed) == 0 {
		msg += fmt.Sprintf("\nInstall %s and ensure its directory is on PATH.", bin)
	} else {
		msg += fmt.Sprintf("\nInstall %s, or pass -country for one of the providers listed above.", bin)
	}
	return forecast.OpErr(forecast.ErrProviderNotFound, "", bin, msg, exec.ErrNotFound)
}

func lookPath(bin, pathEnv string) (string, error) {
	if pathEnv == "" || pathEnv == os.Getenv("PATH") {
		return exec.LookPath(bin)
	}
	// Tests pass an isolated PATH. Search it the same way LookPath does,
	// without mutating the process environment.
	return lookPathIn(bin, pathEnv, runtime.GOOS, os.Getenv("PATHEXT"))
}

func lookPathIn(bin, pathEnv, goos, pathext string) (string, error) {
	windows := goos == "windows"
	var exts []string
	if windows {
		exts = windowsPathExts(pathext)
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			dir = "."
		}
		if windows {
			if found, ok := lookWindows(dir, bin, exts); ok {
				return found, nil
			}
			continue
		}
		candidate := filepath.Join(dir, bin)
		if err := execAbs(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", exec.ErrNotFound
}

// lookWindows finds bin plus a PATHEXT suffix in dir. Matching is
// case-insensitive so the same helper works on a Unix filesystem in tests.
// Extensions are tried in PATHEXT order, matching exec.LookPath.
func lookWindows(dir, bin string, exts []string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	want := strings.ToLower(bin)
	for _, ext := range exts {
		target := want + ext
		for _, e := range entries {
			if strings.ToLower(e.Name()) != target {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if isExecutable(full, e, true) {
				return full, true
			}
		}
	}
	return "", false
}

func execAbs(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() || info.Mode()&0o111 == 0 {
		return exec.ErrNotFound
	}
	return nil
}

func runList(jsonMode bool, stdout io.Writer, pathEnv string) int {
	providers := ScanProviders(pathEnv)
	if jsonMode {
		if providers == nil {
			providers = []InstalledProvider{}
		}
		enc := json.NewEncoder(stdout)
		_ = enc.Encode(struct {
			Providers []InstalledProvider `json:"providers"`
		}{Providers: providers})
		return 0
	}
	writeList(stdout, providers)
	return 0
}

func runForecast(cfg config, provider Provider, stdin io.Reader, stdout io.Writer) error {
	req, err := requestFrom(cfg, stdin)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	rep, err := provider.Fetch(ctx, req)
	if err != nil {
		return err
	}
	if cfg.json {
		return forecast.WriteJSON(stdout, rep)
	}
	writeReport(stdout, rep)
	return nil
}

func requestFrom(cfg config, stdin io.Reader) (Request, error) {
	req := Request{
		Query:  cfg.query,
		ZIP:    cfg.zip,
		City:   cfg.city,
		State:  cfg.state,
		Hourly: cfg.hourly,
	}
	if req.Query != "" || req.ZIP != "" || req.City != "" || req.State != "" {
		return req, nil
	}
	if cfg.json {
		// Forward the empty request so the provider can return its own
		// missing-location error (wx-us: "ZIP is required").
		return req, nil
	}
	prompt := "Enter a location: "
	if cfg.country == "us" {
		prompt = "Enter a US ZIP code: "
	}
	fmt.Fprint(os.Stderr, prompt)
	line, err := readLine(stdin)
	if err != nil {
		return Request{}, err
	}
	if line == "" {
		return Request{}, forecast.OpErr(forecast.ErrMissingLocation, "", "", "no location entered", nil)
	}
	req.Query = line
	return req, nil
}

func readLine(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return "", forecast.OpErr(forecast.ErrMissingLocation, "", "", fmt.Sprintf("read location: %s", err.Error()), err)
		}
		return "", forecast.OpErr(forecast.ErrMissingLocation, "", "", "no location entered", nil)
	}
	return strings.TrimSpace(sc.Text()), nil
}

func usageText() string {
	return `Usage: gowx -country CC [-hourly] [-json] [-zip ZIP] [LOCATION]
       gowx -country CC [-hourly] [-json] -city CITY -state ST
       gowx -list [-json]

Print a weather forecast using the wx-<cc> provider named by -country.
-country is required and must be two lowercase letters (for example us).
gowx looks up wx-<cc> on PATH. Location flags are forwarded to the provider.
Flags can come before or after the location. "--" stops flag parsing.
`
}
