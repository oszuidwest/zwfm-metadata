# Migrating from v2.6.5 to v3

Version 3 changes dynamic expiration, output timing, dashboard data, and several Go APIs used by custom components. This guide assumes an upgrade from v2.6.5. For older installations, also read the intervening [release notes](https://github.com/oszuidwest/zwfm-metadata/releases).

If you only run the binary with JSON configuration, skip [Go API changes](#go-api-changes), but do follow [Test the upgrade](#test-the-upgrade). If you maintain custom Go code, complete every section.

## Dynamic expiration

Remove `roundUpMinutes` from dynamic inputs:

```json
{
  "expiration": {
    "type": "dynamic",
    "minutes": 5
  }
}
```

In v2, a missing or enabled `roundUpMinutes` rounded a track's duration up to the next full minute. In v3, a track expires at its reported duration, rounded to whole seconds, as v2 did with `roundUpMinutes` set to `false`.

When the duration is missing, invalid or rounds to zero, v3 uses `expiration.minutes`. If that is missing or zero, the update expires immediately. In v2 a duration of zero always expired immediately, so items that are sent with duration `0`, such as jingles, can now stay visible for `expiration.minutes`.

## Output delays

`delay` still applies to every update. The new `fallbackDelay` (default `0`) is added when an output moves to an input lower in its priority list, see [Delays and fallback](README.md#delays-and-fallback). The first update after startup and moves to a higher-priority input use only `delay`.

## Configuration validation

V3 centralizes more validation at startup and rejects invalid or ambiguous settings instead of deferring failures until an update is processed. Check for:

- unknown keys anywhere in the file, including the removed `roundUpMinutes` setting and your own keys such as `_comment` outside `payloadMapping`;
- unknown dynamic `expiration.type` values;
- an `expiration.minutes` that is negative or too large;
- a URL without a host;
- an output `delay` or `fallbackDelay` below zero;
- missing, duplicate, or unknown inputs on an output;
- unknown HTTP `responseType` values; and
- invalid payload templates.

An HTTP endpoint that used `"responseType": "custom"` with a payload mapping must use `"responseType": "json"` in v3. A JSON mapping with a single text field now keeps its key: `{"track":"Song"}` where clients previously received `"Song"`.

Polled URLs, `-healthcheck` and updates to Icecast and Stereo Tool no longer follow redirects, so configure the final address. A polled URL and `-healthcheck` now need a 2xx answer, and a polled answer can be at most 1 MiB.

These checks do not replace validation of every external service or application-specific value. Start the new binary with the production configuration before switching traffic.

## Stereo Tool

V3 targets Stereo Tool 11. It writes Streaming Output Song to field `6751` and FM RDS RadioText to field `9985`.

Upgrade Stereo Tool before deploying v3 and add the `rds` formatter to every Stereo Tool output. The formatter keeps RadioText within 64 characters and converts characters outside the RDS character set.

The output sets Stereo Tool's `Input character encoding` to Raw RDS characters. The setting applies to all RDS texts, so do not use accented letters in a PS, Long PS or PTYN text entered in Stereo Tool. Set it back to UTF-8 if you return to v2.

V3 fixes request encoding for metadata containing `/`, `&`, `+`, `%`, or `?`. Check both Song and Current RadioText after the upgrade.

## Dashboard WebSocket

The dashboard WebSocket payload no longer includes the redundant top-level `activeFlows` field or the `available` property on each input.

- Count outputs with a non-empty `currentInput` to replace `activeFlows`.
- Test `status == "available"` to replace an input's `available` property.
- Expect `null` instead of an empty list in `filters` for an input without filters.

A client that received nothing for 10 seconds now gets `{"type":"heartbeat"}`. Custom clients should ignore that message, or use it to detect a dead connection.

Each output now includes `fallbackDelay` next to `delay`. In Go, `core.OutputStatus` replaces the former `web.OutputStatus` and embeds `core.OutputTiming`.

## Go API changes

### Raw configuration settings

`config.InputConfig.Settings` and `config.OutputConfig.Settings` changed from `map[string]any` to `json.RawMessage`. JSON configuration files do not need a change, but Go code that constructs config values directly does.

`utils.ParseJSONSettings` now decodes that raw JSON directly and returns a value instead of a pointer.

An absent or empty `Settings` value now decodes to the zero value of the target type. Unknown keys are rejected instead of silently ignored, so `delay` and `fallbackDelay` must not be in the JSON passed to `ParseJSONSettings` for an output config. Supply timing via `core.OutputSpec.Timing` instead (see below).

### Router registration

`AddInput` and `AddOutput` now receive complete, immutable specs, see `setupInput` and `setupOutput` in [`main.go`](main.go). Register every input before any output that refers to it.

The following v2 configuration methods no longer exist; move their values into the corresponding spec:

| Removed method            | V3 field                               |
| ------------------------- | -------------------------------------- |
| `SetInputType`            | `InputSpec.Type`                       |
| `SetInputPrefixSuffix`    | `InputSpec.Prefix`, `InputSpec.Suffix` |
| `SetInputFilters`         | `InputSpec.Filters`                    |
| `SetInputFilterNames`     | `InputSpec.FilterNames`                |
| `SetOutputType`           | `OutputSpec.Type`                      |
| `SetOutputInputs`         | `OutputSpec.Inputs`                    |
| `SetOutputFormatters`     | `OutputSpec.Formatters`                |
| `SetOutputFormatterNames` | `OutputSpec.FormatterNames`            |

`OutputSpec.Timing` replaces the delay previously stored on each output through `OutputBase.SetDelay`.

The old router getters for those separate maps were also removed. Use `GetInputStatus` or `GetOutputStatus` when you need a complete status snapshot. The exported `InputPrefixSuffix`, `ScheduledUpdate`, and `Timeline` types were router implementation details and have also been removed.

### Custom outputs

`Send` must now return its delivery error and `GetDelay` is gone from `core.Output`. See [Shared rules](EXTENDING.md#shared-rules) for how the router handles that error.

`OutputBase` now stores only the name. Remove calls to `SetDelay`; remove custom uses of `GetDelay` where they are no longer needed. Shared timing belongs in `OutputSpec.Timing`, not in an output-specific config struct.

The built-in output config structs no longer contain `Delay`. Code that creates values such as `config.FileOutputConfig` directly must configure timing on the router.

### Component factories

The formatter and filter registries were replaced by explicit factory switches:

| V2                             | V3                             |
| ------------------------------ | ------------------------------ |
| `formatters.RegisterFormatter` | Add a case to `formatters.New` |
| `formatters.GetFormatter`      | `formatters.New`               |
| `filters.RegisterFilter`       | Add a case to `filters.New`    |
| `filters.GetFilter`            | `filters.New`                  |

Custom component types are therefore source-level extensions compiled into the binary. See [EXTENDING.md](EXTENDING.md) for the current pattern.

### Constructor changes

Most constructors still accept their config by value. These signatures changed:

| Constructor | V3 change |
| --- | --- |
| `inputs.NewDynamicInput` | Now returns `(*DynamicInput, error)` |
| `outputs.NewHTTPOutput` | Now returns `(*HTTPOutput, error)` |
| `outputs.NewWebSocketOutput` | Now returns `(*WebSocketOutput, error)` |
| `outputs.NewIcecastOutput` | Accepts `IcecastOutputConfig` by value instead of pointer |
| `outputs.NewPayloadMapper` | Now returns `(*PayloadMapper, error)` |

Handle these errors during startup. They report invalid expiration types, response types, or templates before the router starts.

### Payload and HTTP helpers

`outputs.ConvertStructuredTextWithType` was removed. Call `outputs.ConvertStructuredText` and set `Type` on the result.

`NewPayloadMapper(nil)` now returns a nil mapper and nil error. Calling `mapper.Apply(metadata)` is valid even when `mapper` is nil; it passes the metadata through unchanged. Invalid templates are returned as constructor errors instead of being logged and retained as raw strings.

`UniversalMetadata.ToTemplateData` now always includes every supported key. Unavailable optional values render as empty strings instead of `<no value>`. Programmatically constructed mappings should use JSON-shaped `[]any` arrays; only objects inside arrays are recursively templated.

`outputs.TemplateFuncs` is no longer exported. Payload mapping supports `lower`, `upper`, and `trim`; custom templates should define their own `template.FuncMap`.

`utils.Do` was removed. Use `utils.DoOK` when only a successful response matters; it closes the body and returns non-2xx responses as errors. Use `utils.Get` when the caller needs to inspect a GET response, and close its body. `utils.Get` no longer follows redirects.

`WebSocketHub.SetOnDisconnect` was removed in v3.2.2. The hub now sends its last broadcast to every new client, so `SetOnConnect` and `ClientCount` were removed too. `NewWebSocketHub` takes the heartbeat interval as its second argument, and zero turns the heartbeat off.

### Shared metadata

`InputBase.GetMetadata` now returns the stored pointer instead of a clone. `Metadata.Clone` and `StructuredText.Clone` were removed. Treat values passed to `SetMetadata`, returned by `GetMetadata`, received through subscriptions, and exposed as `StructuredText.Original` as read-only.

If custom code needs a mutable value, copy it first. Copy `ExpiresAt` separately when a fully independent `Metadata` value is required.

`PassiveComponent.Start` now returns immediately instead of waiting for context cancellation. Components with background work must implement their own `Start` method and stop that work when the context is cancelled.

## Test the upgrade

Keep a copy of the v2 configuration and binary until v3 has run successfully. Then:

1. Run `go test ./...`, `go vet ./...`, and `go build` for deployments with custom code.
2. Start v3 with the production configuration and resolve every validation error before switching traffic. This sends to the real outputs. While v2 is still running, use another `webServerPort` and other output addresses and file names. When you switch, stop v2 and start v3 again with the production values.
3. Confirm the dashboard shows the expected inputs, outputs, delays, and current input selection.
4. Check that a normal update arrives after `delay` and a fallback after `delay + fallbackDelay`. The expiration check runs once per second, so a fallback can be almost one second later.
5. While a fallback is waiting, send another update from the current input and confirm that the fallback is cancelled.
6. For Stereo Tool, send `BLØF / Rock & Roll + 100%?` and inspect Current RadioText and the stored Song value. The generic plugin build has no Song field. Current RadioText shows raw RDS bytes, so `Ø` appears there as `�` while the signal is correct.
