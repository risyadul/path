# Cutover runbook: Mixpanel, Heap and Contentsquare to Path

This runbook moves `android-consumer` and `ios-consumer` from the paid tools to Path, one tool at a
time. Each tool keeps running next to Path ("shadow mode") until Path matches it. A vendor SDK is
removed only after its gate has passed in production.

| Tool | Replaced by | Gate | Removed from |
|---|---|---|---|
| Mixpanel | Path analytics (`Path.track`) | Daily counts of the top 50 events within ±2% for 14 consecutive days | android-consumer (ios-consumer has no Mixpanel) |
| Heap | Path autocapture + defined events | Daily counts of the top 20 Heap defined events within ±5% for 14 consecutive days | android-consumer (Gradle plugin), ios-consumer (SDK) |
| Contentsquare | Path replay + heatmaps | Performance gates, privacy check, replays usable for the team's real questions | android-consumer, ios-consumer |
| AppsFlyer | Not replaced (post-MVP) | – | Stays |

Do the tools in this order: Mixpanel, then Heap, then Contentsquare. Mixpanel is the cheapest to
compare and its gate is automated. Heap and Contentsquare both add main-thread cost today, so
removing them is where users notice a difference.

The 14-day windows run in production time. Nothing in this runbook may be shortened by simulating
days.

## 0. Before any shadow period

- Path server is deployed on the VPS over HTTPS, with backups of the ClickHouse and Postgres
  volumes. `make -C deploy smoke` passes on the server, and the public URL answers `/healthz`.
- The Path project exists, and its write key is in the app's build config (write keys are public by
  design, but keep them out of logs).
- Path SDK release builds meet the performance gates in [Performance gates](#performance-gates).
  The analytics-only build has to meet them too; it is the first Path code most users get.
- The privacy check in [Privacy check](#privacy-check) has passed for the build that will ship.
- Someone owns the shadow period: they read the Migration page every working day and log
  failures and fixes.

## 1. Mixpanel → Path analytics

### 1.1 Prerequisites

1. **Dual-write in a production release.** `android-consumer` sends every `trackEvent` to both
   Mixpanel and `Path.track(sameName, sanitizedProps)` (branch `feat/path-dual-write`). Today the
   flag is on in dev builds only. Ship a release with the flag available in production, default
   off, controlled by the app's existing remote config so it can be turned off without a release.
   Event names must stay identical to the Mixpanel names; the parity job compares by exact name.
2. **Mixpanel service account.** In Mixpanel, Organization Settings → Service Accounts, create an
   account with the Analyst role on the project only. (Do not use the project API secret: Mixpanel
   has deprecated it and retires it on 3 March 2027.) Put its username and secret in
   `deploy/.env` on the server. Never commit them, paste them into tickets, or put them in the
   app.
3. **Mixpanel project timezone.** Read it in Project Settings → Overview and set the same IANA name
   (for example `Asia/Jakarta`) in `PATH_MIXPANEL_TIMEZONE`. Mixpanel stores events in UTC but
   reports daily counts in the project timezone, and the parity job counts Path events on the same
   day boundaries. A wrong timezone shows up as a fixed daily skew on every event.
4. **Parity job.** In `deploy/.env` set:

   | Variable | Value |
   |---|---|
   | `CLICKHOUSE_PARITY_PASSWORD` | New random password; the migrator creates the `path_parity` user with it |
   | `PATH_PARITY_PROJECT_ID` | The Path project UUID |
   | `PATH_MIXPANEL_PROJECT_ID` | Numeric Mixpanel project ID |
   | `PATH_MIXPANEL_SERVICE_ACCOUNT_USER`, `PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET` | From step 2 |
   | `PATH_MIXPANEL_REGION` | `us`, `eu` or `in` (data residency of the Mixpanel project) |
   | `PATH_MIXPANEL_TIMEZONE` | From step 3 |
   | `PATH_PARITY_APP_ID`, `PATH_PARITY_APP_VERSION_PREFIX` | Limit Path events to the app and release that dual-writes |
   | `PATH_MIXPANEL_WHERE` | Optional: the same restriction on the Mixpanel side, e.g. `properties["$app_version_string"] == "3.9.0"`. Uses Mixpanel's `/segmentation` endpoint, which Mixpanel has put in maintenance mode and which costs one query per event; leave it empty unless the Mixpanel project also receives events from apps that do not dual-write |

   Then run `make -C deploy up` (the migrator provisions the user) and
   `docker compose -f deploy/docker-compose.yml --profile parity up -d parity`. The job runs once at
   start and then daily at `PATH_PARITY_RUN_AT` (default 03:00 in the Mixpanel timezone). Check
   `docker compose -f deploy/docker-compose.yml logs parity` for `parity run finished`.

How the job counts (so you can explain a mismatch):

- It compares complete days only, ending yesterday in the Mixpanel timezone, and recomputes the last
  16 days on every run so late uploads from offline phones are picked up.
- Mixpanel counts come from the Query API (`/events`, one call per 50 event names; with
  `PATH_MIXPANEL_WHERE`, `/segmentation` per event). It stays under 50 calls per hour (Mixpanel's
  limit is 60 per project per hour) and backs off on HTTP 429.
- Path counts read `path.events` with `FINAL`, so retried uploads of one event count once.
- Names starting with `$` are never compared (Mixpanel's `$identify`, Path's `$tap` and so on).
- Every compared (day, event) gets a row, including zeros, in `path.parity_daily`.

### 1.2 Shadow period

1. Turn on dual-write for internal users only (staff accounts or the internal test track). Open
   Settings → Migration (`/settings/migration`) the next day. Fix every name in "Only in Mixpanel"
   and "Only in Path" that is a renamed or misspelled event before going wider.
2. Turn dual-write on for 100% of users of the release. The gate compares totals, so a partial
   rollout makes Path counts lower than Mixpanel's on purpose. If you cannot go to 100%, restrict
   both sides to the same users: `PATH_PARITY_PROPERTY` (Path side) and `PATH_MIXPANEL_WHERE`
   (Mixpanel side) on the same flag property.
3. Read the Migration page every working day. For each event outside ±2%, find the cause before
   the next day:
   - Path lower on every day: events lost before upload (check the SDK queue caps and the
     collector's `drop` results), or a code path that calls Mixpanel directly instead of the
     tracker wrapper.
   - Path higher: duplicate `Path.track` calls, or Mixpanel's own deduplication of `$insert_id`.
   - Off on one day only: an outage on one side. Write it in the log; the 14-day count restarts.
   - Small events: the ±2% rule is strict below ~100 events a day (1 event is already 1%). Low
     volume events rarely make the top 50; if one does, keep the rule and wait.

### 1.3 Gate

The gate passes when the Migration page says **Gate passed**: every top-50 event (by Mixpanel
volume over the window) is within ±2% on each of the last 14 consecutive computed days. A day
with no Path events and Mixpanel events, or the reverse, is out of tolerance. A day the job did not
compute breaks the run. The page and `GET /api/v1/projects/{id}/parity?days=14` show the same
result. `days` can widen the window but never shortens the gate: the API evaluates
`max(14, days)` days. If the job's newest computation is more than 36 hours old, the page shows
**Stale** instead of passed or not-enough-data, and the gate is not met until the job runs again;
a failure stays a failure.

Also check, by hand, before moving on:

- Funnels and retention for the three most used Mixpanel reports give the same conversion within
  ±2 percentage points in Path (Insights, Funnels, Retention screens).
- Identity: users who sign in on two devices show as one user in Path's Users screen.

### 1.4 Cutover

1. Point every saved Mixpanel report that people still use to its Path equivalent. List them, save
   each in Path, and send the list to the people who use them.
2. Export Mixpanel raw data for the period you need to keep (Raw Export API or the data pipeline)
   and store it with Path's backups. Path does not import it.
3. Stop sending to Mixpanel: in the next release, the tracker wrapper calls only Path. Keep
   Mixpanel read-only until the contract ends.
4. Remove the Mixpanel SDK from `android-consumer` one release later, once the Path-only release has
   reached most users and no rollback was needed.

## 2. Heap → Path autocapture and defined events

### 2.1 Prerequisites

- The Mixpanel cutover is done or at least in its gate window (one shadow period at a time is
  easier to reason about).
- Path autocapture (`path-autocapture` on Android, `PathAutocapture` on iOS) ships in the same
  release behind the app's remote flag, default off.
- For each of the top 20 Heap defined events (by Heap volume over 30 days), a Path defined event
  exists with an equivalent rule (screen + selector, path id or text). Write the pairs in a table:
  Heap name, Path name, rule.

### 2.2 Shadow period

Turn autocapture on for internal users, then 100% of the release, as in 1.2. Compare daily counts
for the 20 pairs.

**With Heap API access** (Heap's export or query API, which needs an account manager to enable):
pull daily counts per defined event and compare them with Path Insights for the same days and
timezone.

**Without Heap API access** (the team has Heap UI access only):

1. In Heap, Analyze → Graph, pick one defined event, "count of events", daily, the 14-day window,
   and the Heap project timezone. Download the CSV. Repeat for each of the 20 events, or add all of
   them to one graph if Heap allows.
2. In Path Insights, add the paired defined events, measure "Total", granularity "Day", same 14
   days. Path days are UTC on that screen; if Heap's timezone is not UTC, move both to the same
   days before comparing.
3. Put both in one sheet: one row per (day, event), columns Heap, Path, `=(Path-Heap)/Heap`. Flag
   cells where the absolute value is above 0.05.

### 2.3 Gate

All 20 pairs within ±5% on each of 14 consecutive days. The tolerance is wider than Mixpanel's
because autocapture rules on two different SDKs never match one to one (Heap debounces text input
and uses its own element fingerprint). An event that is consistently off by more than 5% needs a
better rule, not a wider tolerance.

### 2.4 Cutover

1. Recreate the Heap reports people still use in Path.
2. In one release, remove the Heap Gradle plugin and SDK from `android-consumer` and the Heap SDK
   from `ios-consumer`. The Gradle plugin rewrites call sites at build time, so check the release
   build's method count and startup benchmark after removal.
3. Keep Heap read-only until the contract ends.

## 3. Contentsquare → Path replay and heatmaps

Replay is the riskiest module: it touches the main thread and captures what users see. Its gates
are about cost and privacy as much as about matching.

### 3.1 Prerequisites

- [Performance gates](#performance-gates) passed for the replay build on the Xiaomi 12T and a
  low-end Android device, and on an iPhone that is at least four years old.
- [Privacy check](#privacy-check) passed for replay frames on both platforms.
- The team agrees which questions replays must answer (for example: why users leave the booking
  form, what an API error looks like to the user). Path's replay must answer them on real sessions
  before Contentsquare goes.

### 3.2 Staged rollout

Replay is controlled by Path's remote config (`/v1/config`): replay `enabled`, a sticky
`sample_rate` per session, `cellular_allowed`, `blocked_app_versions`, and the global
`kill_switch`. Users must also opt in to replay (`Path.optInReplay()`), separately from analytics.

| Stage | `sample_rate` | Who | Hold for | Move on when |
|---|---|---|---|---|
| Internal | 1.0 for an internal build only | Staff | 3 days | No crash, no ANR, frames masked |
| 1% | 0.01 | Production release | 3 days | Crash-free and ANR rate unchanged (Firebase), replay upload ≤ 150 KB/min, self-protection trips < 1% of sessions |
| 10% | 0.10 | Production | 7 days | Same, plus storage growth within the VPS budget |
| 50% | 0.50 | Production | 7 days | Same |
| 100% | 1.0 | Production | – | Same |

At each stage, compare Path's frame metrics with Firebase Performance and Play Console vitals for
the same release. Contentsquare stays on during the whole rollout, so the comparison is fair.

### 3.3 Gate

- Performance gates hold in production telemetry (Path's own self-timing) at 100%.
- Privacy check passes on a sample of 20 production sessions viewed in Path's player.
- The agreed questions can be answered with Path replays and heatmaps for two weeks without
  opening Contentsquare.

### 3.4 Cutover

Remove the Contentsquare SDK and its masking helper from `android-consumer` and `ios-consumer` in
one release per platform. Measure the release with the A/B method in
[Performance gates](#performance-gates): the main-thread cost should drop by roughly what the M0
baseline attributed to Contentsquare.

## Performance gates

From the Path plan, §3.2. Cost is measured as Path minus a build without any tracker, same flow and
device.

| Metric | Gate |
|---|---|
| Main-thread CPU | ≤ +20 ms per second of wall time (2%), cross-checked with Path's self-timing |
| Jank | ≤ +0.2 percentage points |
| Frame p95 / p99 | ≤ +1 / +4 ms |
| Frozen frames | No increase |
| Stalls with a Path frame on the sampled stack | 0 |
| App CPU | ≤ +8% of one core while in use |
| Memory (PSS after the flow) | ≤ +15 MB |
| Upload, steady state | ≤ 150 KB/min with replay |
| SDK init | ≤ 2 ms on the main thread |

How to measure:

1. Release-like builds for every variant: not debuggable, R8 on, baseline profile. Variants: no
   tracker, Path, and the current Contentsquare + Heap build.
2. Devices: Xiaomi 12T and one low-end Android device (≤ 4 GB RAM). The Xiaomi needs the owner to
   accept "Install via USB" on the phone.
3. Run the same scripted flow at least 8 times per variant in ABBA order with Lionscope. Pool the
   per-frame data across runs.
4. A gate passes only if the one-sided 95% upper bound of the difference is within the budget.
5. Debug-build Lionscope runs are diagnostics only and never count for a gate.

## Privacy check

Run this for every build that changes capture code, before any production rollout.

1. Install the build on a test device and route its traffic through mitmproxy (user CA installed
   for the test only; remove it afterwards).
2. Use synthetic values that are easy to search for: a fake name, phone number, email, address and
   card number typed into every input on the flows under test.
3. Search all captured Path requests (`/v1/batch` JSON, `/v1/replay` gzip + protobuf decoded with
   `spec/replay/v1/replay.proto`) for every synthetic value, in plain text, URL-encoded and base64.
   Any hit fails the check.
4. Open the replay frames for those sessions. Every text input, every view marked sensitive, and
   every secure window must be covered by a mask or replaced by the secure-window placeholder.
5. Check that analytics events carry no keys from the dual-write PII strip list (names, phone,
   email, birthdate, gender, address).
6. Record the build, date, flows covered and result in the release notes.

## Rollback

Any of these can be done without an app release:

| Problem | Action |
|---|---|
| Path slows the app or crashes | Set `kill_switch: true` in Path's remote config. SDKs stop all capture and upload on the next config fetch. Turn off the app's own Path flag as well. |
| Replay only | Set replay `enabled: false` or lower `sample_rate`. |
| One bad app version | Add it to `blocked_app_versions`. |
| Path server down during shadow | Nothing to do on devices: SDKs queue on disk and retry. The vendor tools are still the source of truth until their cutover. |
| Path server down after cutover | Devices queue events for up to 7 days (the collector drops older events). Restore the server from backup within that window. |
| Wrong numbers found after a cutover | Re-enable the vendor SDK path in the tracker wrapper with the app's remote flag. Keep the vendor SDK in the app until one release after cutover for exactly this reason. |

## When to remove each vendor SDK

| SDK | Remove when |
|---|---|
| Mixpanel (`android-consumer`) | Analytics gate passed, one release has shipped with Path as the only analytics destination, and no rollback was needed for two weeks after that release reached most users |
| Heap (`android-consumer` plugin + SDK, `ios-consumer` SDK) | Autocapture gate passed and the Heap reports people use are recreated in Path |
| Contentsquare (`android-consumer`, `ios-consumer`) | Replay gate passed at 100% sample rate for two weeks |
| AppsFlyer | Not planned. Attribution stays with AppsFlyer until a post-MVP Path module exists |
