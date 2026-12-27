# ZuidWest FM Metadata

<p align="center">
  <img width="120" height="120" alt="apple-touch-icon" src="https://github.com/user-attachments/assets/04d9491c-b18e-4741-890d-847937109013" />
</p>
     
Metadata routing middleware for radio stations that routes metadata from inputs (playout software, APIs, and static text) to outputs (Icecast, files, and webhooks) with priority-based fallback and configurable delays. Originally designed for ZuidWest FM in the Netherlands.

<img width="1561" height="1406" alt="Scherm­afbeelding 2025-11-01 om 22 51 39" src="https://github.com/user-attachments/assets/b4ccc560-f509-47a1-9f3e-526819b01fec" />

## Table of Contents

- [Quick Start](#quick-start)
- [Migrating from v2](#migrating-from-v2)
- [Configuration](#configuration)
  - [Global Settings](#global-settings)
- [Inputs](#inputs)
  - [Input Feature Comparison](#input-feature-comparison)
  - [Dynamic Input](#dynamic-input)
  - [URL Input](#url-input)
  - [Text Input](#text-input)
  - [Input Options](#input-options)
  - [Input Filters](#input-filters)
- [Outputs](#outputs)
  - [Output Feature Comparison](#output-feature-comparison)
  - [Output Configurations](#output-configurations)
    - [Delays and fallback](#delays-and-fallback)
    - [Icecast Output](#icecast-output)
    - [File Output](#file-output)
    - [URL Output](#url-output)
    - [HTTP Output](#http-output)
    - [WebSocket Output](#websocket-output)
    - [DL Plus Output](#dl-plus-output)
    - [Stereo Tool Output](#stereo-tool-output)
  - [Custom Payload Mapping](#custom-payload-mapping)
- [Formatters](#formatters)
  - [Available Formatters](#available-formatters)
- [Features](#features)
- [API](#api)
- [Command-line options](#command-line-options)
- [Development](#development)
- [License](#license)

## Quick Start

**For production use**, we recommend using [pre-built releases](https://github.com/oszuidwest/zwfm-metadata/releases) or [Docker images](https://github.com/oszuidwest/zwfm-metadata/pkgs/container/zwfm-metadata):

```bash
docker run -v $(pwd)/config.json:/app/config.json -p 9000:9000 ghcr.io/oszuidwest/zwfm-metadata:latest
```

**For development:**

```bash
go build
cp config-example.json config.json
# Edit config.json
./zwfm-metadata
```

Dashboard: http://localhost:9000

## Migrating from v2

Version 3 changes dynamic expiration, output timing, and Stereo Tool support. Read [MIGRATING.md](MIGRATING.md) before upgrading an existing installation or custom output.

## Configuration

The application supports styling customization through the configuration file:

```json
{
  "webServerPort": 9000,
  "debug": false,
  "stationName": "Your Radio Station",
  "brandColor": "#e6007e",
  "inputs": [...],
  "outputs": [...]
}
```

### Global Settings

- `webServerPort` (default: 9000) - Port for the web dashboard and API
- `debug` (default: false) - Enables debug logging
- `stationName` (default: "ZuidWest FM") - Station name displayed in the dashboard and browser title
- `brandColor` (default: "#e6007e") - Brand color (hex) used throughout the dashboard UI

The dashboard automatically adapts to your brand colors, using them for headers, badges, and accent elements throughout the interface.

## Inputs

Configure metadata sources in priority order.

### Input Feature Comparison

| Input Type | Purpose | Update Method | Authentication | Expiration Support | Polling |
|------------|---------|---------------|----------------|--------------------|---------|
| **Dynamic** | Live playout updates | HTTP API | Secret | ✅ (Dynamic/Fixed/None) | ❌ |
| **URL** | External API integration | HTTP polling | N/A | ✅ (via JSON field) | ✅ |
| **Text** | Static fallback | Config file | N/A | ❌ | ❌ |

- **Expiration Support**: Whether metadata expires automatically (Dynamic: based on song duration, Fixed: after a set time, None: never expires)
- **Polling**: Whether the input polls for updates versus receives them via API

### Dynamic Input

HTTP API for live updates

```json
{
  "type": "dynamic",
  "name": "radio-live",
  "prefix": "🎵 Now Playing: ",
  "suffix": " 🎵",
  "settings": {
    "secret": "supersecret123",
    "expiration": {
      "type": "dynamic"
    }
  }
}
```

#### Settings
- `secret` (optional) - Authentication secret for API calls
- `expiration.type` (optional, default: `"none"`) - `"dynamic"` (expires based on song duration), `"fixed"` (expires after a set number of minutes), or `"none"` (never expires)
- `expiration.minutes` (required if type=fixed, optional for type=dynamic) - Number of minutes until expiration. When `type` is `"dynamic"`, this serves as a fallback when the duration parameter is missing, zero, or invalid. A missing or zero value causes immediate expiration in both expiration modes

Dynamic expiration uses the reported duration at whole-second resolution: a track with `duration=03:30` expires 3:30 after it was received, while decimal seconds are rounded to the nearest whole second. Short gaps between tracks (crossfades, jingles) are covered by the output's `fallbackDelay`, see [Delays and fallback](#delays-and-fallback).

#### API Usage
```bash
# Update with all fields (duration enables auto-expiration for type=dynamic)
curl "http://localhost:9000/input/dynamic?input=radio-live&songID=123&artist=Artist&title=Song&duration=03:45&secret=supersecret123"

# Minimal update (only title required)
curl "http://localhost:9000/input/dynamic?input=radio-live&title=Song&secret=supersecret123"

# PlayIt Live example (uses {{macros}} and seconds,microseconds format)
http://localhost:9000/input/dynamic?input=playit-live&title={{html-text}}&songID={{guid}}&duration={{duration}}&secret=supersecret123

# Aeron Studio example (uses <#Placeholders>)
http://localhost:9000/input/dynamic?input=aeron-studio&title=<#Title>&artist=<#Artist>&songID=<#titleid>&duration=<#Duration>&secret=supersecret123
```

#### Parameters
- `input` (required) - Input name from config
- `title` (required) - Song/track title
- `songID` (optional) - Unique song identifier
- `artist` (optional) - Artist name
- `duration` (optional) - Song duration in multiple formats. Leading zeros are optional. Used for auto-expiration when `expiration.type` is `"dynamic"`. Supported formats:
  - **Seconds**: `272` or `272.5` or `272,5` (whole or decimal seconds, comma or period separator; decimals are rounded to the nearest whole second)
  - **MM:SS**: `3:45` or `03:45` (minutes and seconds)
  - **HH:MM:SS**: `1:30:00` or `01:30:00` (hours, minutes, and seconds)
  - Invalid formats cause immediate expiration, or fallback to `expiration.minutes` if configured
- `secret` (required if configured) - Authentication secret

### URL Input

Polls external APIs

```json
{
  "type": "url",
  "name": "nowplaying-api",
  "prefix": "From API: ",
  "suffix": " [Live]",
  "settings": {
    "url": "https://api.example.com/nowplaying",
    "jsonParsing": true,
    "jsonKey": "data.current.title",
    "pollingInterval": 30
  }
}
```

#### Settings
- `url` (required) - URL to poll for metadata. A response over 1 MiB after decompression counts as a failed poll
- `pollingInterval` (required) - Number of seconds between HTTP requests
- `jsonParsing` (optional, default: false) - Parses the response as JSON
- `jsonKey` (required if jsonParsing=true) - Dot-notation path to extract the value (e.g., `"data.song.title"`)
- `expiryKey` (optional) - Dot-notation path to the expiry value in the JSON response. When set, the expiry is parsed and used for metadata expiration. When the expiry is reached, the input polls immediately and the interval starts again from there.
- `expiryFormat` (optional) - Go reference-time layout used to parse the expiry value, for example `"2006-01-02T15:04:05Z07:00"`. Omit it to use RFC3339.

When a poll leaves the input without current metadata (the track has expired, the title is empty, or no poll has succeeded yet), the input polls again after 1, 2, 4, 8, ... seconds, as long as that is sooner than the next regular poll. With an interval of 30 seconds that is at most 5 extra requests. After that only the regular interval remains until there is current metadata again.

Redirects are not followed. A 3xx response counts as a failed poll, so set `url` to the final address.

### Text Input

A static fallback

```json
{
  "type": "text",
  "name": "default-text",
  "settings": {
    "text": "Welcome to ZuidWest FM!"
  }
}
```

#### Settings
- `text` (required) - Static text to display

### Input Options

All input types support:
- `prefix` (optional) - Text prepended to metadata
- `suffix` (optional) - Text appended to metadata
- `filters` (optional) - Array of filters to skip or modify unwanted metadata

### Input Filters

Filters allow you to skip or modify metadata from an input before it reaches any outputs. This is useful for filtering out unwanted content like test tracks, jingles, or placeholder artist names from playout systems that send metadata for all content.

> **Architecture Note**: Filters and formatters serve different purposes. **Filters** decide whether metadata should pass through (accept/reject), while **formatters** transform the text. Filters are configured per-input and run before any formatters.

```json
{
  "type": "dynamic",
  "name": "radio-live",
  "filters": [
    {
      "type": "duration",
      "minSeconds": 30
    },
    {
      "type": "pattern",
      "field": "artist",
      "pattern": "^(Unknown Artist|Various Artists)$",
      "action": "clear"
    },
    {
      "type": "pattern",
      "field": "title",
      "pattern": "(?i)\\b(test|jingle|promo|advert)\\b",
      "action": "skip"
    }
  ],
  "settings": {...}
}
```

#### Filter Types

##### Pattern Filter

Matches metadata fields against regex patterns to clear or skip updates.

- `type` (required) - Must be `"pattern"`
- `field` (required) - Which field to match. Must be one of:
  - `"artist"` - Match against the artist field only
  - `"title"` - Match against the title field only
  - `"both"` - Match against both fields (triggers if either matches)
- `pattern` (required) - Regular expression pattern to match against the field value. Uses Go's [regexp syntax](https://pkg.go.dev/regexp/syntax).
- `action` (optional) - Action to take when pattern matches. Must be one of:
  - `"clear"` (default) - Clear only the matching field, leaving other fields intact
  - `"skip"` - Reject the entire metadata update (no output receives this update)

> **Validation**: Invalid `field` or `action` values will cause the application to fail at startup with a descriptive error message. Both parameters are case-insensitive (`"SKIP"` and `"skip"` are equivalent).

##### Duration Filter

Skips metadata updates where the track duration is below a minimum threshold. Useful for filtering out jingles, bumpers, and other short content.

```json
{
  "type": "duration",
  "minSeconds": 30
}
```

- `type` (required) - Must be `"duration"`
- `minSeconds` (required) - Minimum duration in seconds. Tracks shorter than this are skipped.

Duration formats supported: `"272"` (seconds), `"3:45"` (MM:SS), `"1:30:00"` (HH:MM:SS).

> **Note**: If duration is missing or unparseable, the update passes through (not skipped).

#### Pattern Examples

| Pattern | Matches | Use Case |
|---------|---------|----------|
| `^Unknown Artist$` | Exact match "Unknown Artist" | Clear placeholder artist names |
| `(?i)\\btest\\b` | Case-insensitive word "test" | Skip test tracks |
| `(?i)\\b(jingle\|promo\|advert)\\b` | Any of these words | Skip non-music content |
| `^$` | Empty string | Clear or skip when field is empty |
| `.*` | Any content | Always match (use with caution) |
| `(?i)^station\s*id$` | "Station ID" variations | Skip station identifications |
| `[\x00-\x1F]` | Control characters | Skip malformed metadata |

#### Filter Behavior

**Processing Order:**
1. Input receives raw metadata from the source
2. Filters are evaluated in the order they are configured
3. If a filter returns "skip", processing stops immediately and no output receives the update
4. If all filters pass, the metadata proceeds to formatters and then outputs

**Key Points:**
- Filters run **before** formatters, so patterns match against the raw input metadata
- Filters are applied per-input, affecting all outputs that use that input
- Multiple filters can be configured per input; they are evaluated in order
- When `action: "skip"` triggers, subsequent filters are **not evaluated**
- When `action: "clear"` triggers, the cleared field becomes empty but processing continues
- For `field: "both"` with `action: "clear"`, only the field(s) that actually match are cleared
- When `action: "clear"` results in both artist and title being empty, no update is sent (outputs keep previous content). This is because empty metadata is not valid.

**Fallback Behavior:**
When a filter causes an update to be skipped, the outputs continue displaying their previous content. The system does not automatically fall back to lower-priority inputs-the skip simply prevents the current update from being processed.

#### Examples

**Clear unknown artists but keep the title:**
```json
{
  "type": "pattern",
  "field": "artist",
  "pattern": "^(Unknown|Various|N/A)$",
  "action": "clear"
}
```
- Input: `Artist: "Unknown"`, `Title: "Great Song"`
- Result: `Artist: ""`, `Title: "Great Song"` → Output shows: `"Great Song"`

**Skip jingles and promos entirely:**
```json
{
  "type": "pattern",
  "field": "title",
  "pattern": "(?i)(jingle|promo|station.?id|sweeper)",
  "action": "skip"
}
```
- Input: `Artist: "Radio Station"`, `Title: "Jingle 01"`
- Result: Update is rejected, outputs keep showing previous content

**Filter both artist and title fields:**
```json
{
  "type": "pattern",
  "field": "both",
  "pattern": "(?i)\\btest\\b",
  "action": "skip"
}
```
- Input: `Artist: "Test Artist"`, `Title: "Real Song"` → Skipped (artist matches)
- Input: `Artist: "Real Artist"`, `Title: "Test Track"` → Skipped (title matches)
- Input: `Artist: "Real Artist"`, `Title: "Real Song"` → Passes through

**Clear placeholder values in both fields:**
```json
{
  "type": "pattern",
  "field": "both",
  "pattern": "^(N/A|Unknown|TBA|-)$",
  "action": "clear"
}
```
- Input: `Artist: "N/A"`, `Title: "Unknown"` → Both cleared, no update sent (outputs keep previous content)
- Input: `Artist: "N/A"`, `Title: "Great Song"` → Artist cleared, shows: `"Great Song"`
- Input: `Artist: "John Doe"`, `Title: "N/A"` → Title cleared, shows: `"John Doe"`

**Multiple filters with different actions:**
```json
{
  "filters": [
    {
      "type": "pattern",
      "field": "title",
      "pattern": "(?i)^(jingle|promo|advert)",
      "action": "skip"
    },
    {
      "type": "pattern",
      "field": "artist",
      "pattern": "^(Unknown Artist|Various)$",
      "action": "clear"
    }
  ]
}
```
Processing order:
1. First, check if title starts with jingle/promo/advert → if yes, skip entirely
2. If not skipped, check if artist is a placeholder → if yes, clear artist field
3. Continue to formatters and outputs

## Outputs

Control where formatted metadata is sent.

### Output Feature Comparison

| Output Type | Purpose | Template Support | Authentication |
|-------------|---------|------------------|----------------|
| **Icecast** | Update streaming server metadata | ❌ | Basic Auth |
| **File** | Write to local filesystem | ❌ | N/A |
| **URL** | Send via HTTP GET/POST | ✅ (GET in URL, POST via payloadMapping) | Bearer Token |
| **HTTP** | Serve metadata via GET endpoints | ✅ (via payloadMapping) | N/A |
| **DL Plus** | DAB/DAB+ radio text | ❌ | N/A |
| **WebSocket** | Real-time browser/app updates | ✅ (via payloadMapping) | N/A |
| **Stereo Tool** | Update RDS RadioText and streaming song | ❌ | N/A |

All outputs receive full metadata (artist, title, duration, etc.) via StructuredText. The table shows additional capabilities:

- **Template Support**: Can use Go template functions to transform values (e.g., `{{.title | upper}}`, `{{printf "%.20s" .title}}`)
- **Authentication**: Security mechanisms supported

### Output Configurations

All output types support:
- `inputs` (required) - Array of input names in priority order
- `formatters` (optional) - Array of formatter names to apply

**Note on Templates**: Template functions (like `{{.title | upper}}`) are only available in outputs with template support (URL, HTTP, WebSocket). Other outputs use the formatted text directly and cannot use template syntax in their configuration.

#### Delays and fallback

Every output has two timings:

- `delay` (optional, default: 0) - How many whole seconds every metadata update waits before it is sent. Use this to line up metadata with the audio latency of the destination (an Icecast stream typically runs 10 to 30 seconds behind the studio).
- `fallbackDelay` (optional, default: 0) - Extra whole seconds, on top of `delay`, that the output waits before switching to an input lower in its priority list.

Both values must be zero or greater.

When the current input expires, the next available input is sent `delay + fallbackDelay` seconds later, so it never appears before the delayed audio has finished. The same wait applies when that lower-priority input changes its own metadata while the switch is pending: the pending switch is replaced and the full wait starts again from the change. When a new track arrives on the current input (or a higher-priority one) while the switch is waiting, the switch is cancelled and the new track is sent after the regular `delay`. The fallback delay is therefore a grace period: as long as the next track shows up within that window, short gaps such as crossfades and jingles never reach the output.

Outputs with a delay of 10 seconds or more usually need no `fallbackDelay`, because the regular delay already covers typical gaps. Outputs with a short delay (such as RDS RadioText) should set a `fallbackDelay` of around 15 to 30 seconds, otherwise every gap between tracks briefly shows the fallback text.

A failed delivery is sent again after 1 second. That wait doubles up to 30 seconds and ends when a send succeeds, a newer update arrives, or the input is no longer available. In that last case the output falls back after its usual delays, even if that is the text it showed before. A destination that processed an update but answered with an error or too late can therefore receive it more than once. Permanent errors, such as a wrong password, are retried in the same way. While a delivery keeps failing, the dashboard can already show its input as the current input of the output.

`expires_at` is the optional deadline until which an input's metadata stays available, and it passes through every output unchanged. How it is set depends on the input:

- dynamic input with `expiration.type` `"dynamic"`: the moment the update was received plus its duration, or plus `expiration.minutes` when the duration is missing or invalid
- dynamic input with `expiration.type` `"fixed"`: the moment the update was received plus `expiration.minutes`
- URL input with `expiryKey`: the timestamp from the upstream JSON
- text input, or dynamic input with `expiration.type` `"none"`: no `expires_at`

Outputs never add `delay` or `fallbackDelay` to it. An output with a 27 second delay delivers a track 27 seconds after it was received, but `expires_at` still marks the deadline at the input. A client that runs its own timer on `expires_at` therefore clears a track while the delayed audio can still be playing, and shows its own fallback during gaps that `fallbackDelay` would hide. Adding the output delay to the value would not fix this, because the next track can arrive later than any fixed offset.

Clients should show the last update until the output sends the next one. When the current input expires, an available lower-priority input is sent after `delay + fallbackDelay`, unless a new update replaces that pending fallback. To end a track with a fallback text, list such an input on the output, for example a `text` input. Without an available lower-priority input, nothing is sent when the current input expires.

```json
{
  "type": "stereotool",
  "name": "rds",
  "inputs": ["radio-live", "default-text"],
  "settings": {
    "delay": 0,
    "fallbackDelay": 20,
    "hostname": "localhost",
    "port": 8080
  }
}
```

#### Icecast Output

Updates streaming server metadata

```json
{
  "type": "icecast",
  "name": "main-stream",
  "inputs": ["radio-live", "nowplaying-api", "default-text"],
  "formatters": ["ucwords"],
  "settings": {
    "delay": 2,
    "server": "localhost",
    "port": 8000,
    "username": "source",
    "password": "hackme",
    "mountpoint": "/stream"
  }
}
```

##### Settings
- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `server` (required) - Icecast server hostname/IP
- `port` (required) - Icecast server port
- `username` (required) - Icecast username (usually "source"). Icecast 2.4 refuses updates with source credentials from another IP than the encoder; use the admin user then, with `tls` on when the network is not trusted
- `password` (required) - Icecast password
- `mountpoint` (required) - Stream mountpoint (e.g., "/stream")
- `tls` (optional, default: false) - Connect over HTTPS, so the credentials are not sent in clear text. The Icecast port must be a TLS listener. Redirects are not followed, so an HTTP to HTTPS redirect makes every update fail: turn `tls` on and set `port` to the HTTPS port

Icecast forgets the title when the server restarts or the source reconnects, so the output sends the current title again every minute. MP3 listeners then receive the same title once more. On an Ogg mount, Icecast starts a new logical stream for every title it receives, also when it is the same one.

#### File Output

Writes metadata to the filesystem.

```json
{
  "type": "file",
  "name": "nowplaying-file",
  "inputs": ["radio-live", "default-text"],
  "formatters": ["uppercase"],
  "settings": {
    "delay": 0,
    "filename": "/tmp/nowplaying.txt"
  }
}
```

##### Settings
- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `filename` (required) - Full path to output file

**Note**: File output writes the formatted text as-is. To transform text, use formatters like `uppercase`, `lowercase`, `ucwords`, or `rds`. Template functions are not available for file outputs.

#### URL Output

Sends metadata via HTTP GET or POST requests. Supports both GET requests with URL templates and POST requests with JSON payloads.

##### POST Request Example
```json
{
  "type": "url",
  "name": "webhook",
  "inputs": ["radio-live", "nowplaying-api", "default-text"],
  "formatters": ["ucwords"],
  "settings": {
    "delay": 1,
    "url": "https://api.example.com/metadata",
    "method": "POST",
    "bearerToken": "your-bearer-token-here",
    "payloadMapping": {
      "station": "My Radio Station",
      "now_playing": {
        "title": "{{.title | upper}}",
        "artist": "{{.artist | lower}}",
        "text": "{{print .artist \" - \" .title}}",
        "duration_seconds": "{{.duration}}"
      },
      "metadata": {
        "has_artist": "{{if .artist}}true{{else}}false{{end}}",
        "truncated_title": "{{printf \"%.30s\" .title}}",
        "source": "{{.source}}"
      }
    }
  }
}
```

##### GET Request Example (TuneIn)
```json
{
  "type": "url",
  "name": "tunein",
  "inputs": ["radio-live"],
  "settings": {
    "method": "GET",
    "url": "http://air.radiotime.com/Playing.ashx?partnerId=YOUR_PARTNER_ID&partnerKey=YOUR_PARTNER_KEY&id=YOUR_STATION_ID&title={{.title}}&artist={{.artist}}",
    "delay": 0
  }
}
```

##### Settings
- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `url` (required) - Target URL (supports Go templates for GET requests)
- `method` (required) - HTTP method: "GET" or "POST"
- `bearerToken` (optional) - Authorization bearer token
- `payloadMapping` (optional) - Custom JSON payload structure for POST requests (see [Custom Payload Mapping](#custom-payload-mapping))

##### HTTP Methods

**GET Requests:**
- Use Go template syntax in the URL (see [URL Templates](#url-templates-get-requests) below)
- Supports template functions for value transformation
- Ideal for services like TuneIn that expect metadata in the URL

**POST Requests:**
- Send JSON payload in the request body
- Support custom payload mapping with template syntax (see [Custom Payload Mapping](#custom-payload-mapping))
- Include bearer token authentication if configured
- No automatic URL encoding (values are in JSON body, not URL)

##### URL Templates (GET Requests)

When using GET requests, the URL output supports Go template syntax for dynamic URL construction. **Every value a `{{ }}` action prints is automatically URL-encoded**, after any template functions have run. Text outside the actions is not escaped by the template, except that a space in the query is sent as `%20`.

**Available Template Fields:**
- `{{.title}}` - Song/track title
- `{{.artist}}` - Artist name
- `{{.songID}}` - Unique song identifier
- `{{.duration}}` - Song duration
- `{{.formatted_metadata}}` - Complete formatted text after formatters
- `{{.source}}` - Name of the input providing this metadata
- `{{.source_type}}` - Type of input (e.g., "dynamic", "url", "text")
- `{{.updated_at}}` - Update timestamp (RFC3339)
- `{{.expires_at}}` - Expiration timestamp of the input (RFC3339, empty if none). Excludes the output `delay`, see [Delays and fallback](#delays-and-fallback)

**Template Functions:**

Custom formatting functions:
- `{{.title | upper}}` - Convert to uppercase
- `{{.title | lower}}` - Convert to lowercase
- `{{.title | trim}}` - Remove leading/trailing whitespace

Built-in Go template functions for formatting:
- `{{.title | urlquery}}` - URL-encode a value (for GET requests this encodes twice, so leave it out)
- `{{.title | html}}` - HTML-escape special characters
- `{{.title | js}}` - JavaScript-escape for safe inclusion in JS strings
- `{{printf "%.20s" .title}}` - Format with printf (truncate to 20 chars)
- `{{print .artist " - " .title}}` - Concatenate multiple values
- `{{len .title}}` - Get length of a string

Conditional logic (built-in):
- `{{if .artist}}{{.artist}} - {{end}}{{.title}}` - Conditional inclusion
- `{{or .empty .title}}` - Use first non-empty value
- `{{and .artist .title}}` - Check if both values exist

**Automatic URL Encoding for GET Requests:**

For GET requests, every printed value is automatically URL-encoded. This means special characters like `&`, `?`, `=`, `#` are handled safely without manual intervention:

- With `title: "Rock & Roll"` and `artist: "AC/DC"`
- Template: `?title={{.title}}&artist={{.artist}}`
- Result: `?title=Rock+%26+Roll&artist=AC%2FDC`

**Examples:**

Basic template:
```json
{
  "type": "url",
  "name": "metadata-api",
  "settings": {
    "method": "GET",
    "url": "http://api.example.com/update?title={{.title}}&artist={{.artist}}"
  }
}
```

Using template functions:
```json
{
  "url": "http://api.example.com/update?title={{.title | upper}}&artist={{.artist | lower}}"
}
```

Advanced template examples:
```json
{
  "url": "http://api.example.com/update?text={{print .artist \" - \" .title}}"
}
```

```json
{
  "url": "http://api.example.com/update?title={{printf \"%.30s\" .title}}"
}
```

```json
{
  "url": "http://api.example.com/update?{{if .artist}}artist={{.artist}}&{{end}}title={{.title}}"
}
```

Complex URL with path and query parameters:
```json
{
  "url": "http://api.example.com/station/{{.source}}/song/{{.songID}}?title={{.title}}&artist={{.artist}}&duration={{.duration}}"
}
```

Note: The `urlquery` function is available but typically not needed for GET requests due to automatic encoding. It may be useful in special cases like building encoded values for other purposes.

#### HTTP Output

Serves metadata via GET endpoints with multiple response formats

```json
{
  "type": "http",
  "name": "metadata-api",
  "inputs": ["radio-live", "nowplaying-api", "default-text"],
  "formatters": ["ucwords"],
  "settings": {
    "delay": 0,
    "endpoints": [
      {
        "path": "/api/nowplaying.json",
        "responseType": "json"
      },
      {
        "path": "/api/current.txt",
        "responseType": "plaintext"
      },
      {
        "path": "/api/custom.json",
        "responseType": "json",
        "payloadMapping": {
          "station": "My Radio",
          "track": "{{.title}}",
          "artist": "{{.artist}}"
        }
      }
    ]
  }
}
```

##### Settings
- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `endpoints` (required) - Array of HTTP endpoints to serve

##### Endpoint Configuration
- `path` (required) - URL path for the endpoint
- `responseType` (optional) - Response format: `json` (default), `xml`, `plaintext`, or its alias `text`
- `payloadMapping` (optional) - Custom response structure (see [Custom Payload Mapping](#custom-payload-mapping))

##### Response Types
- **JSON**: Standard metadata object with all fields
- **XML**: XML with escaped content
- **Plaintext**: Just the formatted metadata text

#### WebSocket Output

Broadcasts metadata to connected clients with real-time updates.

```json
{
  "type": "websocket",
  "name": "websocket-server",
  "inputs": ["radio-live", "nowplaying-api", "default-text"],
  "formatters": ["ucwords"],
  "settings": {
    "delay": 0,
    "path": "/metadata",
    "heartbeatInterval": 30,
    "payloadMapping": {...}  // See Custom Payload Mapping section
  }
}
```

##### Settings
- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `path` (required) - URL path for WebSocket connections (e.g., "/metadata", "/ws")
- `heartbeatInterval` (optional, default: 0) - Whole seconds without a message after which a client receives `{"type":"heartbeat"}`. `0` disables the heartbeat. The heartbeat is not affected by `payloadMapping`
- `payloadMapping` (optional) - Custom JSON message structure (see [Custom Payload Mapping](#custom-payload-mapping))

**Note**: WebSocket endpoints are served on the main web server port (default: 9000), not on a separate port. All WebSocket operations use write timeouts to prevent hanging connections.

##### Heartbeat

Metadata updates only arrive when something changes, and a programme name can stay the same for hours. The server already sends WebSocket ping frames, but browsers handle those internally and never expose them to JavaScript. When a connection dies without a close (sleep and resume, a network change), a browser client cannot tell a dead connection from a quiet one and keeps showing the last track.

With `heartbeatInterval` set, every client receives a message at least that often. A client can treat a longer silence as a dead connection: show its own fallback and reconnect. Allow some slack, for example twice the interval.

##### Client Connection Example

JavaScript, with `heartbeatInterval` set to 30. Replace the console messages with your metadata display and unavailable-state UI:
```javascript
function connect() {
  const ws = new WebSocket('ws://localhost:9000/metadata');
  let watchdog;
  function reconnect() {
    clearTimeout(watchdog);
    ws.onopen = ws.onmessage = ws.onclose = null;
    ws.close();
    console.log('Metadata unavailable');
    setTimeout(connect, 3000); // Do not wait for the closing handshake.
  }
  function resetWatchdog() {
    clearTimeout(watchdog);
    watchdog = setTimeout(reconnect, 60000);
  }
  ws.onopen = resetWatchdog;
  ws.onclose = reconnect;
  ws.onmessage = (event) => {
    resetWatchdog();
    const message = JSON.parse(event.data);
    if (message.type === 'heartbeat') {
      return;
    }
    console.log('Metadata update:', message);
  };
  resetWatchdog(); // Also bound the initial connection attempt.
}
connect();
```

Keep showing the last message while the connection is healthy. Updates are already delayed to match the audio, and an output with an available lower-priority input sends it after the configured delays, so a client timer on `expires_at` would run ahead of the stream, see [Delays and fallback](#delays-and-fallback).

#### DL Plus Output

Generates DL Plus format for DAB/DAB+ transmission

```json
{
  "type": "dlplus",
  "name": "dlplus-output",
  "inputs": ["radio-live", "nowplaying-api", "default-text"],
  "formatters": ["ucwords"],
  "settings": {
    "delay": 0,
    "filename": "/tmp/dlplus.txt"
  }
}
```

##### Settings
- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `filename` (required) - Full path to output file

##### Output Format
Generates ODR-PadEnc compatible DL Plus files with parameter blocks:
```
##### parameters { #####
DL_PLUS=1
DL_PLUS_TAG=4 0 5
DL_PLUS_TAG=1 9 9
DL_PLUS_ITEM_RUNNING=1
DL_PLUS_ITEM_TOGGLE=0
##### parameters } #####
Artist - Song Title
```

The output automatically:
- Calculates accurate artist and title positions from StructuredText field boundaries
- Generates correct DL_PLUS_TAG entries (type 4 for ARTIST, type 1 for TITLE)
- Sets DL_PLUS_ITEM_RUNNING=1 for tracks (with artist+title), 0 for station/program info
- Alternates DL_PLUS_ITEM_TOGGLE between 0 and 1 on each update to indicate content changes
- Preserves accurate positions even after formatters modify the text

Note: ODR-PadEnc automatically re-reads DL files before each transmission.

#### Stereo Tool Output

Updates Stereo Tool's RDS RadioText and streaming song metadata.

```json
{
  "type": "stereotool",
  "name": "stereotool-rds",
  "inputs": ["radio-live", "nowplaying-api", "default-text"],
  "formatters": ["rds"],
  "settings": {
    "delay": 2,
    "fallbackDelay": 20,
    "hostname": "localhost",
    "port": 8080
  }
}
```

##### Settings

- `delay` (optional, default: 0) - Number of seconds to delay metadata updates
- `fallbackDelay` (optional, default: 0) - Extra seconds, on top of `delay`, before switching to a lower-priority input, see [Delays and fallback](#delays-and-fallback)
- `hostname` (required) - Stereo Tool server hostname/IP
- `port` (required) - Stereo Tool HTTP server port (typically 8080)

##### Notes

- Uses Stereo Tool 11's undocumented JSON API: `9985` for RadioText and `6751` for Song. Stereo Tool answers a refused update with HTTP 200, so the output reads the response and reports it as an error. The generic plugin build has no Song field, and that is not reported.
- Escapes the characters Stereo Tool reads as RDS text formatting (`/`, `:`, `<`, `>`, `|` and `\`) in the RadioText field, so they are sent as text. Stereo Tool's JSON API cuts text off at its quote character, so a title with both a double quote and an apostrophe has its double quote sent as `'`.
- Requires the `rds` formatter to enforce the 64-character RadioText limit and clean the input.
- Keep `Input character encoding` in Stereo Tool on UTF-8. In Raw RDS characters mode the UTF-8 this output sends goes on air unconverted.
- Stereo Tool's Current RadioText monitor shows the raw RDS bytes, so `ø` shows as `�` there while the signal is correct. See [#39](https://github.com/oszuidwest/zwfm-metadata/issues/39).

### Custom Payload Mapping

**URL** (POST method), **HTTP**, and **WebSocket** outputs support custom payload mapping to transform the output format to match any JSON structure that your API expects.

#### How It Works
- **Static values**: Any string without `{{}}` is used as-is
- **Field references**: Use `{{.fieldname}}` to reference metadata fields
- **Template functions**: Use pipe syntax for transformations, e.g., `{{.title | upper}}`
- **Nested objects**: Create complex JSON structures with nested mappings
- **Arrays of objects**: Template strings inside objects in arrays are expanded; non-object array values are copied as-is
- **Mixed templates**: Combine static text with fields, e.g., `"Now playing: {{.title}}"`

#### Available Fields
- `{{.formatted_metadata}}` - The formatted text after applying formatters
- `{{.songID}}` - Song identifier
- `{{.title}}` - Song title
- `{{.artist}}` - Artist name
- `{{.duration}}` - Song duration
- `{{.updated_at}}` - When the metadata was updated (RFC3339 format)
- `{{.expires_at}}` - When the metadata expires at the input (RFC3339 format, empty if no expiration). Excludes the output `delay`, see [Delays and fallback](#delays-and-fallback)
- `{{.type}}` - Output-specific message type: `"metadata_update"` for WebSocket, `"url"` for URL POST, and an empty string for HTTP
- `{{.source}}` - Name of the input that provided this metadata
- `{{.source_type}}` - Type of the input (e.g., "dynamic", "url", "text")

#### Available Template Functions

Custom functions (added for payload mapping):
- `{{.field | upper}}` - Convert to uppercase
- `{{.field | lower}}` - Convert to lowercase
- `{{.field | trim}}` - Remove leading/trailing whitespace

Built-in Go template functions (also available):
- `{{.field | urlquery}}` - URL-encode a value (useful if building URLs in JSON)
- `{{.field | html}}` - HTML-escape special characters
- `{{.field | js}}` - JavaScript-escape for safe inclusion in JS strings
- `{{printf "%.20s" .field}}` - Format with printf (e.g., truncate to 20 chars)
- `{{print .artist " - " .title}}` - Concatenate multiple values
- `{{len .field}}` - Get length of a string
- `{{if .artist}}{{.artist}} - {{end}}{{.title}}` - Conditional inclusion
- `{{or .empty .default}}` - Use first non-empty value

#### Default Payloads

When `payloadMapping` is not specified:

URL Output (POST method):
```json
{
  "formatted_metadata": "Artist - Title",
  "songID": "12345",
  "title": "Title",
  "artist": "Artist",
  "duration": "3:45",
  "updated_at": "2023-12-01T15:30:00Z",
  "expires_at": "2023-12-01T15:33:45Z",
  "source": "radio-live",
  "source_type": "dynamic"
}
```

WebSocket Output:
```json
{
  "type": "metadata_update",
  "formatted_metadata": "Artist - Title",
  "songID": "12345",
  "title": "Title",
  "artist": "Artist",
  "duration": "3:45",
  "updated_at": "2023-12-01T15:30:00Z",
  "expires_at": "2023-12-01T15:33:45Z",
  "source": "radio-live",
  "source_type": "dynamic"
}
```

#### Examples

##### Custom API Format
```json
{
  "payloadMapping": {
    "event": "{{.type}}",
    "station": "My Radio Station",
    "now_playing": {
      "song": "{{.title}}",
      "artist": "{{.artist}}",
      "full_text": "{{.formatted_metadata}}"
    },
    "metadata": {
      "song_id": "{{.songID}}",
      "duration": "{{.duration}}",
      "timestamp": "{{.updated_at}}",
      "expires": "{{.expires_at}}"
    }
  }
}
```

Output:
```json
{
  "event": "metadata_update",
  "station": "My Radio Station",
  "now_playing": {
    "song": "Imagine",
    "artist": "John Lennon",
    "full_text": "John Lennon - Imagine"
  },
  "metadata": {
    "song_id": "12345",
    "duration": "3:04",
    "timestamp": "2023-12-01T15:30:00Z",
    "expires": "2023-12-01T15:33:04Z"
  }
}
```

##### Simple Format
```json
{
  "payloadMapping": {
    "title": "{{.title}}",
    "artist": "{{.artist}}",
    "timestamp": "{{.updated_at}}"
  }
}
```

Output:
```json
{
  "title": "Imagine",
  "artist": "John Lennon",
  "timestamp": "2023-12-01T15:30:00Z"
}
```

##### Mixed Static and Dynamic Content
```json
{
  "payloadMapping": {
    "message": "Now playing: {{.title}} by {{.artist}}",
    "station_info": {
      "name": "My Radio Station",
      "frequency": "101.5 FM",
      "region": "Amsterdam"
    },
    "expires_at": "{{.expires_at}}"
  }
}
```

##### Source Tracking
```json
{
  "payloadMapping": {
    "title": "{{.title}}",
    "artist": "{{.artist}}",
    "metadata_source": {
      "input_name": "{{.source}}",
      "input_type": "{{.source_type}}",
      "reliability": "{{if eq .source_type \"dynamic\"}}live{{else if eq .source_type \"url\"}}automated{{else}}static{{end}}"
    }
  }
}
```

##### Using Template Functions
```json
{
  "payloadMapping": {
    "title_upper": "{{.title | upper}}",
    "artist_lower": "{{.artist | lower}}",
    "clean_text": "{{.formatted_metadata | trim}}",
    "display": "NOW PLAYING: {{.title | upper}} BY {{.artist | upper}}"
  }
}
```

Output:
```json
{
  "title_upper": "IMAGINE",
  "artist_lower": "john lennon",
  "clean_text": "John Lennon - Imagine",
  "display": "NOW PLAYING: IMAGINE BY JOHN LENNON"
}
```

## Formatters

Transform metadata fields (artist, title) before sending to outputs. Formatters operate on individual fields within StructuredText, preserving field boundaries for accurate position tracking.

**Formatters vs Templates**:
- **Formatters** apply to ALL output types and transform fields before output processing
- **Templates** (e.g., `{{.title | upper}}`) are only available in URL, HTTP, and WebSocket outputs
- Use formatters when you want the same transformation for all outputs, use templates for output-specific formatting

### Available Formatters

#### uppercase
Converts to uppercase
```
"Artist - Song Title" → "ARTIST - SONG TITLE"
```

#### lowercase
Converts to lowercase
```
"Artist - Song Title" → "artist - song title"
```

#### ucwords
Converts to title case
```
"artist - song title" → "Artist - Song Title"
```

#### rds
Radio Data System formatter (64-character limit)
```
"<b>Very Long Artist Name</b> feat. Someone - Very Long Song Title (Extended Remix Version)"
→ "Very Long Artist Name - Very Long Song Title"
```

Smart processing for RDS compliance:
- **HTML cleaning**: Strips all HTML tags (`<b>`, `<i>`, `<span>`, `<script>`) and decodes entities (`&amp;` → `&`, `&lt;` → `<`, `&quot;` → `"`, `&shy;` → soft hyphen, `&nbsp;` → non-breaking space)
- **RDS character set**: Keeps the characters of the basic RDS character set that Stereo Tool 11.06 sends correctly, and converts the rest to the closest match. Examples:
  - `BLØF`, `Café` and `Straße` stay as they are
  - `Ł` → `L`, while `ódź` stays as it is
  - Characters without a match are dropped

- **Punctuation**: Converts typographic quotes, dashes, ellipses and non-breaking spaces to ASCII (`Don’t` → `Don't`), and `€` to `EUR`
- **Single-line output**: Converts newlines (`\n`, `\r`) and tabs (`\t`) to spaces for RDS displays
- **Smart shortening**: Runs only while the complete output, including prefix and suffix, exceeds 64 characters. It rechecks the length after every step:
  1. Removes all parenthesized segments from the title, then from the artist
  2. Removes all bracketed segments from the title, then from the artist
  3. Removes trailing featured-artist clauses (`feat.`, `ft.`, `featuring`, `with`, or `&`) from the artist, then from the title
  4. Removes a final hyphen-delimited title segment when it contains `Remix`, `Mix`, `Edit`, `Version`, `Instrumental`, `Acoustic`, `Live`, `Remaster`, or `Radio`
  5. Truncates at word boundaries with `...` if the output is still too long

### Usage

Formatters can be applied individually or chained together in sequence. When multiple formatters are specified, each formatter modifies the StructuredText fields in sequence.

#### Single Formatter
```json
{
  "type": "icecast",
  "name": "main-stream",
  "formatters": ["rds"],
  "settings": {...}
}
```

#### Chained Formatters
```json
{
  "type": "icecast",
  "name": "main-stream",
  "formatters": ["ucwords", "rds"],
  "settings": {...}
}
```
Formatters are applied in order: `ucwords` first (converts to title case), then `rds` (applies 64-character limit and RDS compliance).

#### Chaining Examples

**Example 1: Title Case + RDS Compliance**
```
Input:    "john lennon - imagine (remastered)"
ucwords:  "John Lennon - Imagine (Remastered)"
rds:      "John Lennon - Imagine"
```

**Example 2: RDS Compliance + Uppercase**
```json
{
  "formatters": ["uppercase", "rds"]
}
```
```
Input:      "very long artist name feat. someone - very long song title (extended remix)"
uppercase:  "VERY LONG ARTIST NAME FEAT. SOMEONE - VERY LONG SONG TITLE (EXTENDED REMIX)"
rds:        "VERY LONG ARTIST NAME FEAT. SOMEONE - VERY LONG SONG TITLE"
```

**Example 3: Lowercase Only**
```json
{
  "formatters": ["lowercase"]
}
```
```
Input:     "Artist Name - Song Title"
lowercase: "artist name - song title"
```

**Note:** The order of formatters matters. For example, `["rds", "uppercase"]` first truncates to 64 characters, then converts to uppercase, while `["uppercase", "rds"]` first converts to uppercase, then truncates. Keep `rds` last: `uppercase` after it can create capitals outside the RDS character set, such as `Ŵ`.

## Features

- **Priority fallback**: Outputs use the first available input in the priority list
- **Input filtering**: Suppress unwanted metadata (jingles, test tracks, placeholders) before it reaches outputs
- **Configurable delays**: Synchronizes timing across different outputs, with a separate fallback delay that bridges short gaps between tracks
- **Input expiration**: Dynamic inputs expire automatically; URL inputs can use an expiry field from their JSON response
- **Prefix/suffix support**: Adds station branding to inputs
- **Text formatting**: Transform metadata with formatters (uppercase, title case, RDS compliance)
- **Web dashboard**: Real-time status at http://localhost:9000 with WebSocket updates and a connection status indicator

## API

### Update Metadata
```bash
curl "http://localhost:9000/input/dynamic?input=radio-live&title=Song&artist=Artist&duration=03:45"
```

## Command-line options

```text
-config string
    Path to the JSON configuration file (default: config.json)
-healthcheck string
    Request the given URL and exit successfully when it returns a 2xx status. Redirects are not followed
-version
    Print the version, commit, and build time, then exit
```

Run `./zwfm-metadata -help` to print the built-in help. Examples:

```bash
./zwfm-metadata -config /etc/zwfm-metadata/config.json
./zwfm-metadata -healthcheck http://127.0.0.1:9000/
./zwfm-metadata -version
```

## Development

Development requires Go 1.27.2 or newer. Install Bun before changing the dashboard assets.

```bash
go fmt ./...
go test ./...
go vet ./...
go build ./...
golangci-lint run --timeout=5m
bun install --frozen-lockfile
bun run lint
```

Set `"debug": true` in `config.json` for detailed logging.

### Extending

See `EXTENDING.md` for detailed guidance on adding new inputs, outputs, formatters, and filters. Key patterns include:

- All outputs receive `*core.StructuredText` with full metadata access
- Filters implement `core.Filter` interface (accept/reject semantics)
- Formatters implement `core.Formatter` interface (text transformation)
- Using `ConvertStructuredText()` (outputs package) for JSON/webhook payloads
- Embedding base types (`core.InputBase`, `core.OutputBase`) for common functionality
- Using `core.PassiveComponent` for components without background tasks

## License

MIT
