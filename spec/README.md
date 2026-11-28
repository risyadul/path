# Path wire contract

[JSON Schema Draft 2020-12](schema/v1/) defines the v1 payloads.
[Collector OpenAPI 3.1](openapi/collector.v1.yaml) defines the HTTP endpoints.
Replay uploads are reserved for M4.

## Ingest a batch

The collector checks the 10 MB uncompressed body and 2,000-event limits before
schema validation and returns HTTP 413 if either limit is exceeded. Malformed
JSON or an invalid batch envelope returns HTTP 400. The envelope accepts any JSON
value in an `events` entry so the collector can validate each entry independently.

With a valid envelope, the collector returns HTTP 200 with exactly one result
for each input event. Each result includes the event's zero-based `index` and may
include its `event_id`. SDKs correlate results by index. An invalid event,
including an unknown `type` or `interaction`, gets `drop` and a reason at its
index. Events larger than 1 MB uncompressed or dated more than one hour in the
future also get `drop` and a reason. The collector processes the other events in
the batch independently. JSON number tokens may contain at most 64 characters
and three exponent digits, excluding the exponent sign. The validator reports
a JSON Pointer relative to the event or envelope. A violation in an event
drops that event. A violation in the envelope returns HTTP 400.

Before schema validation the validator also rejects an event whose
`element.nodes` has more than 30 items or whose `properties` has more than 254
keys, because the schema library would otherwise check every item before
reporting the limit. Patterns never run on strings longer than 4,096 bytes and
each match has a 50 ms timeout; both cases count as no match. When an event
holds several invalid numbers, the reported location is the first in key order.
`schema_version` is compared numerically, so `1.0` equals `1`; collectors must
not parse it as an integer token.

SDKs truncate free-form strings and event property names to their schema limits
before sending. The collector performs the same truncation before validating
each event. Limits count Unicode code points. SDKs must send timestamps and
UUIDs in their specified formats. The collector requires valid calendar dates
and offsets in addition to the timestamp's lexical shape.

Send network route templates or redact IDs, email addresses and tokens from the
path. Remove queries and fragments. Order autocapture nodes from the target
outward and set `text` to `null` after the fourth entry.

## Version and compatibility

Keep v1 changes additive. Preserve the meaning and accepted values of existing
fields. Add new event and response fields as optional and update the conformance
schemas and fixtures when the SDK begins emitting them. Use a new schema and API
version for breaking changes.

Collectors and SDKs are tolerant readers. Store-released SDKs can stay installed
for months, and self-hosted collectors may upgrade after a new SDK ships.
Deploying updated validators first helps coordinated deployments, but both readers
must tolerate newer data during version skew.

- **Collector.** Keep the batch envelope strict. Accept unknown fields on
  structured event objects, including nested objects such as `context.app` and
  `element.nodes[]`. Strip and count unknown fields before storage. Keep
  developer-supplied event properties that satisfy the property schema. An older
  collector drops an event with an unknown `type` or `interaction` with a
  per-event reason.
- **SDK.** Ignore unknown fields in batch and config responses, including
  `replay`. Treat unknown replay quality values as `low`. Discard any
  `unmask` rule containing an unknown field or match key. For other rules,
  treat an unknown action or match key as `mask` and apply the known match
  criteria. If a mask rule has only unknown criteria, it masks all elements
  as a last resort. Count each mask-all fallback in
  `path.config.masking_rule_fallback` when applying the config. Always mask
  secure or password inputs, regardless of remote rules. The response schemas
  describe current server output. Apply the reader fallbacks when a newer
  server sends an unfamiliar value.

## Fetch configuration

Send `app_version`, `sdk_name`, and `sdk_version` with `GET /v1/config`. Use
the SDK name and version reported in event context. The collector omits or
rewrites masking rules that the requested SDK does not understand while
preserving masking for sensitive elements. Cache responses by project and all
three query values. Store and reuse an ETag only for the same cache key, and
use that cached configuration when the server returns HTTP 304.

## Validate

Run `go test ./...` from this directory with Go 1.26. The suite checks fixtures,
validates the OpenAPI document against the [official OpenAPI 3.1 schema][oas],
and resolves its payload schema references offline.

In Go, import `github.com/risyadul/path/spec`. Use
`spec.Validate(spec.KindBatchRequest, rawJSON)` for the envelope and
`spec.ValidateEvent(rawEvent)` for each normalized raw entry. In the collector,
decode one JSON document into a `map[string]any` with a `json.Decoder` using
`UseNumber()`, and reject trailing content. Call `spec.ValidateValue` with
`spec.KindBatchRequest` for the envelope. For each event object, truncate the
schema-limited strings and property names in the decoded map, then call
`spec.ValidateValue(spec.KindEvent, event)` directly. This avoids marshaling
an event back to JSON and decoding it again. Pass other JSON values through
the same event validator so they receive a drop result at their index. The
collector handles HTTP limits, normalization, unknown-field metrics, and
result assembly.

Run both collector validation benchmarks with
`go test -run '^$' -bench '^BenchmarkValidateBatch2000$' ./...`. They use the
same 2,000-event mix and report time, bytes allocated, and allocations per event.

SDK producer tests use the [conformance schemas](schema/v1/conformance/),
exposed in Go as `KindConformanceBatchRequest`, `KindConformanceEvent`, and
`KindConformanceElement`. They also reject unknown fields in structured request
objects. Collector ingestion uses the live schemas in `schema/v1/`.

Fixtures are grouped under `fixtures/` as `valid`, `invalid`,
`forward-compatible`, and `per-event-drop`. Forward-compatible fixtures pass
live validation and fail SDK conformance. Per-event-drop batches pass live
envelope validation and contain one invalid entry. The rejection suites record
the expected JSON Pointer and failure in `expectations.json`.

[oas]: https://spec.openapis.org/oas/3.1/schema/2026-11-05
