# Changelog

## Unreleased

## [1.2.0] - 2026-12-06

- `-city` and `-state` look up a US city (`gowx -city "Sac City" -state IA`). They must be passed together, and they cannot be combined with a ZIP. `-state` is a 2-letter code for a state or DC, matched without regard to case.
- City lookups use Nominatim structured search (`city`, `state`, `country`, `format`). ZIP lookups still use `postalcode`. The place name still comes from `display_name`.
- When NWS returns HTTP 404 with the title "Marine Forecast Not Supported", gowx says there is no land forecast for that point and suggests `-city` and `-state`. This is only that error. gowx does not fetch marine forecasts.
- Those failures use the same `-json` error object as the other errors. `-json` is applied before the new flag rules are checked, so a bad city or state still prints JSON when `-json` was passed.
