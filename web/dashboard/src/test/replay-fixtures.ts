import type { HeatmapScreen, Heatmap } from "@/lib/api/heatmaps"
import type { ReplayManifest, ReplaySummary } from "@/lib/api/replays"
import type { ProjectSettings } from "@/lib/api/settings"
import type { ReplayChunk, ReplayRecord } from "@/lib/replay/decode"
import { encodeReplayChunk } from "./replay-encode"

export const SESSION_ID = "019c9000-d000-7000-8000-000000000001"
export const T0 = Date.UTC(2026, 10, 28, 9, 0, 0)

/** A 1×1 WebP, so frames have real (if tiny) image bytes. */
const WEBP = Uint8Array.from(
  atob("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA"),
  (char) => char.charCodeAt(0),
)

export function replayChunk(
  index: number,
  records: ReplayRecord[],
  span: { start: number; end: number },
): ReplayChunk {
  return {
    schemaVersion: 1,
    sessionId: SESSION_ID,
    anonymousId: "019c9000-d000-7000-8000-0000000000aa",
    userId: "u_40210",
    chunkIndex: index,
    startedAtMs: span.start,
    endedAtMs: span.end,
    context: {
      appVersion: "2.14.0",
      appBuild: "214",
      osName: "Android",
      osVersion: "16",
      deviceModel: "Pixel 9",
      sdkName: "path-android",
      sdkVersion: "0.1.0",
    },
    records,
  }
}

export const frame = (tMs: number): ReplayRecord => ({
  kind: "frame",
  tMs,
  image: WEBP,
  format: 1,
  widthPx: 720,
  heightPx: 1600,
  pxPerDp: 2,
  secure: false,
})

export const secureFrame = (tMs: number): ReplayRecord => ({
  kind: "frame",
  tMs,
  image: new Uint8Array(),
  format: 0,
  widthPx: 0,
  heightPx: 0,
  pxPerDp: 0,
  secure: true,
})

/** Two chunks: Home with a tap, a 20 s idle gap, then a secure Payment screen. */
export const playerChunks = [
  replayChunk(
    0,
    [
      {
        kind: "viewport",
        tMs: T0,
        widthDp: 360,
        heightDp: 800,
        orientation: 0,
      },
      { kind: "screen", tMs: T0, name: "Home", seq: 1 },
      frame(T0 + 100),
      {
        kind: "touch",
        tMs: T0 + 2000,
        phase: 1,
        xDp: 180,
        yDp: 400,
        pointerId: 0,
      },
      {
        kind: "touch",
        tMs: T0 + 2080,
        phase: 3,
        xDp: 180,
        yDp: 400,
        pointerId: 0,
      },
    ],
    { start: T0, end: T0 + 3000 },
  ),
  replayChunk(
    1,
    [
      { kind: "screen", tMs: T0 + 23_000, name: "Payment", seq: 2 },
      secureFrame(T0 + 23_100),
      {
        kind: "touch",
        tMs: T0 + 25_000,
        phase: 1,
        xDp: 40,
        yDp: 700,
        pointerId: 0,
      },
    ],
    { start: T0 + 23_000, end: T0 + 30_000 },
  ),
]

export const replaySummary: ReplaySummary = {
  session_id: SESSION_ID,
  started_at: new Date(T0).toISOString(),
  ended_at: new Date(T0 + 30_000).toISOString(),
  duration_ms: 30_000,
  person_id: "5a2b7c1e-1111-4222-8333-944455556666",
  user_id: "u_40210",
  anonymous_id: "019c9000-d000-7000-8000-0000000000aa",
  chunk_count: 2,
  screens: ["Home", "Payment"],
  frame_count: 1,
  secure_frame_count: 1,
  touch_count: 3,
  event_count: 3,
  byte_size: 2048,
  app_version: "2.14.0",
  os_name: "Android",
  os_version: "16",
  device_model: "Pixel 9",
  sdk_name: "path-android",
  sdk_version: "0.1.0",
}

const chunkUrl = (index: number) =>
  `/api/v1/projects/p1/replays/${SESSION_ID}/chunks/${String(index)}`

export const manifest: ReplayManifest = {
  replay: replaySummary,
  chunks: playerChunks.map((chunk, index) => ({
    index,
    started_at: new Date(chunk.startedAtMs).toISOString(),
    ended_at: new Date(chunk.endedAtMs).toISOString(),
    byte_size: 1024,
    url: chunkUrl(index),
  })),
  events: [
    {
      event_id: "e1",
      event: "Home",
      type: "screen",
      timestamp: new Date(T0).toISOString(),
      screen_name: "Home",
      rage: false,
      dead: false,
    },
    {
      event_id: "e2",
      event: "$tap",
      type: "autocapture",
      timestamp: new Date(T0 + 2000).toISOString(),
      screen_name: "Home",
      rage: true,
      dead: false,
    },
    {
      event_id: "e3",
      event: "Payment Started",
      type: "track",
      timestamp: new Date(T0 + 23_500).toISOString(),
      screen_name: "Payment",
      rage: false,
      dead: false,
    },
  ],
  events_truncated: false,
}

/** The chunk responses the API streams (already gunzipped by the browser). */
export function chunkResponse(index: number) {
  const chunk = playerChunks[index]
  if (!chunk) throw new Error(`No fixture chunk ${String(index)}`)
  return new Response(encodeReplayChunk(chunk).slice(), {
    headers: { "Content-Type": "application/x-protobuf" },
  })
}

export const heatmapScreens: HeatmapScreen[] = [
  { screen_name: "Checkout", taps: 1200, rage_taps: 31, dead_taps: 88 },
  { screen_name: "Home", taps: 640, rage_taps: 2, dead_taps: 10 },
]

export const heatmap: Heatmap = {
  screen_name: "Checkout",
  kind: "all",
  taps: 1200,
  rage_taps: 31,
  dead_taps: 88,
  persons: 412,
  viewport: { width_dp: 360, height_dp: 800 },
  elements: [
    {
      selector: "LinearLayout:eq(0)>Button:eq(1)#pay",
      path_id: "pay_button",
      target_class: "Button",
      target_text: "Pay now",
      taps: 800,
      rage_taps: 30,
      dead_taps: 0,
      persons: 380,
      bounds: { x: 16, y: 720, w: 328, h: 56 },
    },
    {
      selector: "LinearLayout:eq(0)>TextView:eq(3)#promo",
      path_id: null,
      target_class: "TextView",
      target_text: null,
      taps: 300,
      rage_taps: 1,
      dead_taps: 88,
      persons: 120,
      bounds: { x: 16, y: 300, w: 328, h: 40 },
    },
  ],
  points: [
    { x_dp: 182, y_dp: 746, count: 640 },
    { x_dp: 186, y_dp: 750, count: 160 },
    { x_dp: 90, y_dp: 318, count: 300 },
  ],
  frame: null,
}

export const settings: ProjectSettings = {
  replay: {
    enabled: false,
    sample_rate: 0,
    max_fps: 1,
    quality_wifi: "medium",
    quality_cellular: "low",
    cellular_allowed: false,
    retention_days: 30,
  },
  masking_rules: [],
  blocked_app_versions: [],
  kill_switch: false,
  updated_at: null,
}
