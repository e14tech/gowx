# gowx provider specification

This document is the contract between `gowx` and a country provider named `wx-<cc>`. A provider can be written in any language. `gowx` only requires an executable on `PATH` that speaks the CLI and JSON described here.

The reference implementation is `wx-us` in this repository.

## Binary name

- The provider executable is named `wx-<cc>`.
- `<cc>` is exactly two lowercase ASCII letters `a-z` (ISO 3166-1 alpha-2 style), for example `wx-us` or `wx-de`.
- `gowx -country us` looks up `wx-us` with a `PATH` search. Names such as `wx-config`, `wx-USA`, or `wx-usa` are not providers.
- On Windows the file may use a `PATHEXT` suffix such as `wx-us.exe`. `gowx -list` still reports the provider as `wx-us`.

## Invocation

`gowx` runs:

```
wx-<cc> -json [-hourly] [-zip ZIP] [-city CITY] [-state STATE] [-- QUERY]
```

Rules:

- `-json` is always passed. Providers must write JSON even if they also accept being run without `-json`.
- `-hourly` asks for the hourly forecast instead of the daily summary. Omit it for daily.
- `-zip` is a postal code when the caller used `gowx -zip`.
- `-city` and `-state` are forwarded as given. Pairing and country-specific validation belong in the provider, not in `gowx`.
- `QUERY` is the positional location (`gowx -country us 50583` becomes `wx-us -json -- 50583`). `--` stops flag parsing so a query that starts with `-` stays a location.
- Flags may appear in any order. Providers should accept flags before or after the location, matching `gowx`.
- `gowx` does not validate US ZIP codes or US state names. `wx-us` does.

A provider may ignore flags it does not use, but it must not treat an unknown required location as success.

## Success

- Exit code `0`.
- Stdout is one JSON object: the forecast report below.
- Stderr should be empty on success.

### Forecast object

This is the same object `gowx -json` printed in v1.2.0.

```json
{
  "location": "Sac City, IA",
  "lat": "42.4171",
  "lon": "-94.9960",
  "mode": "daily",
  "periods": [
    {
      "name": "Today",
      "startTime": "2026-11-19T06:00:00-06:00",
      "temperature": 64,
      "temperatureUnit": "F",
      "windSpeed": "2 to 10 mph",
      "windDirection": "SW",
      "shortForecast": "Sunny",
      "detailedForecast": "Sunny. High near 64.",
      "isDaytime": true
    }
  ],
  "alerts": [
    {
      "event": "Frost Advisory",
      "headline": "Frost Advisory until Friday morning",
      "severity": "Minor",
      "description": "Frost is expected.",
      "ends": "2026-11-20T08:00:00-06:00"
    }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `location` | Place name to display |
| `lat`, `lon` | Coordinates as strings, typically 4 decimal places |
| `mode` | `daily` or `hourly` |
| `periods` | Array of forecast periods. Use `[]`, never `null` |
| `alerts` | Array of active alerts. Use `[]`, never `null` |

Period fields: `name` and `startTime` are omitted when empty. `detailedForecast` is omitted when absent. `temperature`, `temperatureUnit`, `windSpeed`, `windDirection`, `shortForecast`, and `isDaytime` are always present.

Alert fields: `event` is required. `headline`, `severity`, `description`, and `ends` are omitted when empty.

`gowx` prints this object as a text report by default, or reprints the same JSON when the user passes `-json`.

## Failure

- Exit code non-zero (`1` for a lookup or input error).
- Prefer one JSON error object on **stdout**.
- A provider may also write a human-readable line on **stderr**.
- `gowx` uses the stdout JSON error when it is present. Otherwise it reports the exit status and stderr.

### Error object

This is the same object `gowx -json` printed in v1.2.0.

```json
{
  "error": {
    "code": "invalid_zip",
    "message": "ZIP must be 5 digits (or ZIP+4), got \"abcde\"",
    "hint": "Ask for a 5-digit US ZIP code.",
    "retryable": false,
    "input": "abcde"
  }
}
```

| Field | Meaning |
| --- | --- |
| `code` | Stable machine-readable code |
| `message` | Full error sentence |
| `hint` | Short hint a chatbot can relay |
| `retryable` | `true` for timeouts, HTTP 429, and HTTP 5xx |
| `input` | Location that was given, when there is one |
| `httpStatus` | Upstream HTTP status, only when an HTTP call failed |
| `service` | Upstream service name, only when an HTTP call failed |

`code`, `message`, `hint`, and `retryable` are always present. Omit `input`, `httpStatus`, and `service` when they do not apply.

### Provider error codes

Providers should reuse these v1.2.0 codes when they apply:

| Code | Typical cause |
| --- | --- |
| `invalid_args` | Bad flag combination, city without state, unknown state |
| `invalid_zip` | Postal code failed the provider's format check |
| `missing_zip` | No location was given |
| `missing_location` | No location was given (non-US providers) |
| `geocode_not_found` | Geocoder returned no hit |
| `geocode_failed` | Geocoder HTTP or decode failure |
| `nws_points_failed` | Forecast metadata lookup failed |
| `nws_forecast_failed` | Forecast lookup failed |
| `nws_alerts_failed` | Alerts lookup failed |
| `marine_forecast` | Point is marine-only; no land forecast |
| `timeout` | Deadline exceeded |
| `canceled` | Request canceled |
| `internal` | Unexpected failure |

A provider for another country may use the same codes or add codes of its own. Keep `code` stable.

## `gowx` CLI errors

These codes come from `gowx` itself, not from a provider:

| Code | Cause |
| --- | --- |
| `missing_country` | `-country` was omitted |
| `invalid_country` | `-country` was not two lowercase letters `a-z` |
| `provider_not_found` | `wx-<cc>` was not on `PATH` |
| `provider_failed` | Provider exited non-zero without a JSON error, or wrote invalid JSON |
| `timeout` | Provider exceeded the `gowx` timeout |
| `canceled` | User canceled the request |

`gowx -list` prints installed providers. With `-json` it prints:

```json
{"providers":[{"code":"us","name":"wx-us","path":"/usr/local/bin/wx-us"}]}
```

## Minimal provider checklist

1. Install as `wx-<cc>` on `PATH`.
2. Accept `-json`, `-hourly`, `-zip`, `-city`, `-state`, a positional query, and `--`.
3. On success, write the forecast object to stdout and exit 0.
4. On failure, write the error object to stdout and exit non-zero.
5. Validate locations for that country inside the provider.
