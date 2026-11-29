# Path wire contract

[JSON Schema Draft 2020-12](schema/v1/) defines the v1 payloads.
[Collector OpenAPI 3.1](openapi/collector.v1.yaml) defines the HTTP endpoints.
[Dashboard API OpenAPI 3.1](openapi/api.v1.yaml) defines the session-authenticated API under `/api`.
Tests validate both documents against the OpenAPI 3.1 meta-schema and the
dashboard API's component examples against their schemas.
Replay uploads use the [protobuf schema](replay/v1/replay.proto) and
`POST /v1/replay`; see [Upload replay](#upload-replay).

## Ingest a batch

The collector checks the 2.5 MB (2,500,000 bytes) uncompressed body and
2,000-event limits before schema validation. Exceeding either limit returns
HTTP 413 with an [error body](schema/v1/error-response.json) whose `code` is
`batch_too_large` or `too_many_events`. A gzip body that expands to more than
50 times its wire size (and over 64 KiB) returns HTTP 413 with
`compression_ratio_exceeded`. The same batch always gets the same 413, so SDKs
cap batches below the limits and split a batch after a 413 instead of retrying
it unchanged. HTTP 429 with `Retry-After` means only transient contention, such
as the collector's in-flight byte budget; retry the same batch after the delay.
Malformed JSON or an invalid batch envelope returns HTTP 400. The envelope
accepts any JSON value in an `events` entry so the collector can validate each
entry independently.

With a valid envelope, the collector returns HTTP 200 with exactly one result
for each input event. Each result includes the event's zero-based `index` and may
include its `event_id`. SDKs correlate results by index. An invalid event,
including an unknown `type` or `interaction`, gets `drop` and a reason at its
index. Events larger than 1 MB uncompressed get `drop` with `event_too_large`.
The collector processes the other events in the batch independently.

`accepted` means storage acknowledged the event. A `batch_id` identifies one
exact set of events. When storage fails or is busy, every valid event gets
`retry`; resend the `retry` events unchanged under the same `batch_id`. Never
add events to a used `batch_id` or reuse it for other events; after HTTP 413
nothing was stored, so split the events into batches with new IDs. Send a fresh
`sent_at` on every attempt, because clock-skew correction compares it with the
time the attempt arrives. Dropped events must not be resent. While storage is
failing, the collector answers HTTP 503 with `Retry-After` without storing
anything; resend the same batch after the delay.

Storage is at-least-once. The collector deduplicates inserts by project,
`batch_id` and the exact event IDs, which usually drops a resent batch, but a
retry can still be stored twice. Consumers deduplicate by
`(project_id, event_id)`.

The collector corrects device clock skew with the batch's `sent_at`. When the
receive time and `sent_at` differ by more than two minutes, it shifts every
event timestamp in the batch by that difference. After correction, an event
more than one hour in the future gets `drop` with `future_timestamp`, and an
event older than seven days gets `drop` with `stale_timestamp`. The collector
stores both the corrected and the original client timestamp. JSON number tokens may contain at most 64 characters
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

## Upload replay

Send one gzip-compressed `ReplayChunk` per `POST /v1/replay` with
`Content-Type: application/x-protobuf` and `Content-Encoding: gzip`. A chunk
holds at most 1 MiB before compression, 10,000 records and 512 KiB per frame
image. The collector stores it only while `/v1/config` reports replay enabled
for the project, the kill switch is off, and the session is sampled by the rule
in replay.proto. HTTP 200 with `{"status":"accepted"}` means the chunk is
stored and indexed. HTTP 403 (`replay_disabled`, `replay_not_sampled`) means
stop uploading replay until a later config fetch enables it. HTTP 400 and 413
are final for that chunk; 429 and 503 carry `Retry-After`, after which the SDK
resends the same chunk. The first stored copy of a chunk wins: resending the
same chunk (the same bytes before gzip) returns 200, so retries are
idempotent, while other content under a stored `chunk_index` gets 409
`chunk_conflict`. Every chunk of a session must
carry the same `anonymous_id` (409 `session_conflict`), and a session stores at
most 200 MiB of chunks (413 `session_too_large`). HTTP 409 is final for that
chunk. A chunk that ends more than a minute in the future is shifted to end at
arrival time; one that starts more than seven days before arrival is rejected
with `stale_chunk`. Chunks are stored under the session start encoded in the
UUIDv7 `session_id`, which must be at most a day ahead of the server clock.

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
the SDK name and version reported in event context. The collector serves the
same masking rules to every SDK name and version; it does not filter or rewrite
them per SDK. Each SDK applies the tolerant-reader fallbacks above, which fail
closed, so a rule it does not understand masks more, never less. Cache
responses by project and all three query values. Store and reuse an ETag only for the same cache key, and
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
