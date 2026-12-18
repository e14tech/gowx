# Changelog

## Unreleased

## [2.0.1] - 2026-12-18

- `gowx -list` and missing-provider errors find Windows providers such as `wx-us.exe` (and `.cmd` / `.bat`) using `PATHEXT`. A matching Windows file is treated as executable.
- Custom-`PATH` lookup also resolves those Windows extensions, matching `exec.LookPath`.

## [2.0.0] - 2026-12-18

- Breaking: `gowx` is a provider front-end. `-country <cc>` is required; there is no US default.
- `gowx` looks up `wx-<cc>` on `PATH`, validates that `<cc>` is two lowercase letters, and prints a verbose error that lists installed providers when `-country` is missing or the binary is not found.
- `gowx -list` scans `PATH` for executables named `wx-` plus two lowercase letters and ignores unrelated tools such as `wx-config`.
- The US National Weather Service client, ZIP checks, city/state checks, retries, and marine-only handling moved to the reference provider `wx-us`.
- `gowx` still prints the v1 text report by default and the v1 JSON schema with `-json`. Providers speak that same JSON contract, documented in `PROVIDER_SPEC.md`.
- Module path is `github.com/e14tech/gowx/v2`. Install with `go install github.com/e14tech/gowx/v2/cmd/gowx@v2.0.0` and `go install github.com/e14tech/gowx/v2/cmd/wx-us@v2.0.0`.
- ollama-door tools must add `"-country", "us"` to the `gowx` argv list.

## [1.2.0] - 2026-12-06

- `-city` and `-state` look up a US city (`gowx -city "Sac City" -state IA`). They must be passed together, and they cannot be combined with a ZIP. `-state` is a 2-letter code for a state or DC, matched without regard to case.
- City lookups use Nominatim structured search (`city`, `state`, `country`, `format`). ZIP lookups still use `postalcode`. The place name still comes from `display_name`.
- When NWS returns HTTP 404 with the title "Marine Forecast Not Supported", gowx says there is no land forecast for that point and suggests `-city` and `-state`. This is only that error. gowx does not fetch marine forecasts.
- Those failures use the same `-json` error object as the other errors. `-json` is applied before the new flag rules are checked, so a bad city or state still prints JSON when `-json` was passed.
