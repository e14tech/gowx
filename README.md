# gowx

gowx prints a weather forecast by calling a country provider named `wx-<cc>`. The reference provider in this repository is `wx-us`, which uses Nominatim and the National Weather Service.

`-country` is required. v2 does not default to the United States.

See [PROVIDER_SPEC.md](PROVIDER_SPEC.md) for the provider CLI and JSON contract.

## Install

```
go install github.com/e14tech/gowx/v2/cmd/gowx@v2.0.0
go install github.com/e14tech/gowx/v2/cmd/wx-us@v2.0.0
```

Both binaries need to be on `PATH`. From a checkout:

```
go install ./cmd/gowx ./cmd/wx-us
```

## Usage

```
gowx -list
gowx -country us 50583
gowx -country us -zip 50583
gowx -country us -hourly 50583
gowx -country us 50583 -hourly
gowx -country us -json 50583
gowx -country us 50583 -json
gowx -country us -city "Sac City" -state IA
gowx -country us -city "Sac City" -state IA -json
gowx -country us -json -hourly -city Springfield -state MO
```

`gowx -list` prints every `wx-<cc>` provider found on `PATH`. Names such as `wx-config` are ignored. On Windows, a provider may be installed as `wx-us.exe` (or another `PATHEXT` suffix) and is listed as `wx-us`.

With no location, text mode asks for one. For `-country us` the prompt is `Enter a US ZIP code:`. `-json` does not prompt; the provider returns a structured error.

Flags can come before or after the location, so `50583 -hourly` and `-hourly 50583` do the same thing. `--` stops flag parsing; anything after it is a plain argument.

`-hourly` prints the hourly forecast instead of the daily summary. `-json` prints the forecast as one JSON object on stdout. Text mode is the default. Text-mode errors go to stderr as `gowx: ...`. JSON-mode errors are one object on stdout and exit code 1.

`gowx` forwards `-zip`, `-city`, `-state`, and the positional location to the provider. US ZIP rules and 2-letter `-state` checks live in `wx-us`. `-city` and `-state` still have to be passed together for a US city lookup, and they cannot be combined with a ZIP.

The error object has a stable `code` a chatbot can branch on, the full `message`, a short `hint` to relay, and `retryable`. `input` is the location that was given, when there is one. `httpStatus` and `service` (`nominatim` or `nws`) appear only when an upstream call failed. Timeouts, HTTP 429, and HTTP 5xx set `retryable` to true.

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

Some ZIP centroids fall in the water. ZIP 99762 (Nome) is one. NWS then returns HTTP 404 with the title `Marine Forecast Not Supported`. `wx-us` does not fetch a marine forecast. It reports that there is no land forecast for that point and suggests `-city` and `-state`. The `-json` code for that case is `marine_forecast`.

Provider codes: `invalid_args`, `invalid_zip`, `missing_zip`, `geocode_not_found`, `geocode_failed`, `nws_points_failed`, `nws_forecast_failed`, `marine_forecast`, `nws_alerts_failed`, `timeout`, `canceled`, `internal`.

`gowx` codes: `missing_country`, `invalid_country`, `provider_not_found`, `provider_failed`.

## Calling gowx from ollama-door

[ollama-door](https://github.com/e14tech/ollama-door) runs a tool as an argv list and replaces `{param}` with the model's argument. v2 requires `-country`. US tools should add `"-country", "us"`:

```json
{
  "name": "get_weather",
  "description": "Weather for a US city and state",
  "params": {
    "city": "City name",
    "state": "2-letter state code"
  },
  "command": ["/usr/local/bin/gowx", "-country", "us", "-city", "{city}", "-state", "{state}", "-json"],
  "timeout": "15s",
  "status": "Checking the weather..."
}
```

Go's flag package always consumes the next argument as a string flag's value. `{city}` is the value of `-city` even when that text starts with `-`, so the value cannot turn another flag on or off. `-city -hourly -state IA` looks up a city named `-hourly`. It does not enable `-hourly`.

A positional ZIP is different. `gowx -country us -json {zip}` treats a value such as `-hourly` as a flag. Put `--` before the ZIP so it stays an argument:

```json
"command": ["/usr/local/bin/gowx", "-country", "us", "-json", "--", "{zip}"]
```

The object uses one schema for both views. Text is printed from the struct. JSON field names come from the struct tags:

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

`mode` is `daily` or `hourly`. A period includes the name, start time, temperature, wind, and the short forecast. `detailedForecast` is included only when NWS sent one. `isDaytime` is there because JSON encodes the same period value the text view prints. An alert includes `description` and `ends` when those are present. Empty `name` or `startTime` values are left out.

## Output

The default view has three parts:

1. **TODAY** — temperature, wind, and the full `detailedForecast` for the current period. When the forecast starts at night (a normal evening run), this is tonight's low and description.
2. **NEXT 7 DAYS** — one line per day: the day name, the daytime high, the following night's low, and the short forecast (`Sunny`, `Mostly Cloudy`, and so on). At most 7 days. Today's line is included so the overnight low sits next to the high. A leading night period is not a row in this list.
3. **ALERTS** — active alerts for that point, or `none`.

## How it works

`gowx -country us 50583` looks up `wx-us` on `PATH` and runs it with the same location flags. `wx-us` makes three HTTP calls, in order:

1. **Place to latitude and longitude.** `GET https://nominatim.openstreetmap.org/search` with `country` (`United States`) and `format=json`. A ZIP also sends `postalcode`. A city sends `city` and `state` (the 2-letter code, such as `IA`) instead of `postalcode`. The body is a JSON array. The first hit is used and the coordinates are rounded to 4 decimal places. The name returned from that lookup is the hit's `display_name`. The printed place still prefers the city and state from the NWS points response when that response includes them.
2. **Coordinates to forecast links.** `GET https://api.weather.gov/points/{lat},{lon}` returns `properties.forecast`, `properties.forecastHourly`, and the city and state.
3. **Forecast and alerts.** The provider GETs the forecast URL from step 2 (or the hourly URL with `-hourly`) and `https://api.weather.gov/alerts/active?point={lat},{lon}`.

Nominatim's usage policy asks for a descriptive User-Agent and light traffic. The provider sends `gowx (github.com/e14tech/gowx/v2)` and makes one geocode request per run. NWS wants that same User-Agent plus `Accept: application/geo+json`.

One shared `http.Client` has a timeout. Network errors and HTTP 5xx responses are retried with exponential backoff. The retry stops if you hit Ctrl-C.

Query strings are built with `net/url`, not `fmt.Sprintf`, so characters like the space in `United States` are escaped by the URL package.

To add another country, write a `wx-<cc>` program that follows [PROVIDER_SPEC.md](PROVIDER_SPEC.md).

## Example

`gowx -country us 50583` (Sac City, IA):

```
Sac City, IA (42.4171, -94.9960)

TODAY
Today: high 64°F, wind 2 to 10 mph SW
Sunny. High near 64, with temperatures falling to around 57 in the afternoon. Southwest wind 2 to 10 mph.

NEXT 7 DAYS
Today            high 64°F, low 44°F, Sunny
Friday           high 67°F, low 52°F, Mostly Sunny
Saturday         high 59°F, low 32°F, Rain Showers
Sunday           high 43°F, low 20°F, Sunny
Monday           high 40°F, low 19°F, Mostly Sunny
Tuesday          high 36°F, low 18°F, Partly Sunny
Wednesday        high 37°F, low 18°F, Mostly Sunny

ALERTS
none
```
