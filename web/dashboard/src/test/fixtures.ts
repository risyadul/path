import type {
  FunnelResult,
  InsightsResult,
  InsightsSeries,
  RetentionResult,
} from "@/lib/api/analysis"
import type { Person, PersonSummary } from "@/lib/api/persons"

/** Dense daily points over Nov 1–4, 2026. */
export function points(values: readonly number[], start = "2026-11-01") {
  return values.map((v, index) => ({
    t: new Date(
      Date.parse(`${start}T00:00:00Z`) + index * 86_400_000,
    ).toISOString(),
    v,
  }))
}

export const insightsResult: InsightsResult = {
  series: [
    {
      label: "Order Created",
      event: "Order Created",
      measure: "total",
      breakdown_value: null,
      total: 100,
      points: points([10, 20, 30, 40]),
    },
    {
      label: "Cart Viewed",
      event: "Cart Viewed",
      measure: "uniques",
      breakdown_value: null,
      total: 70,
      points: points([5, 15, 25, 25]),
    },
  ],
  compare: null,
}

const [orders, carts] = insightsResult.series as [
  InsightsSeries,
  InsightsSeries,
]

export const insightsWithCompare: InsightsResult = {
  ...insightsResult,
  compare: [
    {
      ...orders,
      total: 80,
      points: points([20, 20, 20, 20], "2026-10-28"),
    },
    {
      ...carts,
      total: 0,
      points: points([0, 0, 0, 0], "2026-10-28"),
    },
  ],
}

export const funnelResult: FunnelResult = {
  steps: [
    {
      event: "Cart Viewed",
      count: 1000,
      conversion_from_first: 1,
      conversion_from_previous: 1,
      median_seconds_from_previous: null,
    },
    {
      event: "Checkout Started",
      count: 400,
      conversion_from_first: 0.4,
      conversion_from_previous: 0.4,
      median_seconds_from_previous: 95,
    },
    {
      event: "Order Created",
      count: 250,
      conversion_from_first: 0.25,
      conversion_from_previous: 0.625,
      median_seconds_from_previous: 7_200,
    },
  ],
  breakdowns: [
    {
      value: "Android",
      steps: [
        {
          event: "Cart Viewed",
          count: 600,
          conversion_from_first: 1,
          conversion_from_previous: 1,
          median_seconds_from_previous: null,
        },
        {
          event: "Checkout Started",
          count: 300,
          conversion_from_first: 0.5,
          conversion_from_previous: 0.5,
          median_seconds_from_previous: 80,
        },
        {
          event: "Order Created",
          count: 210,
          conversion_from_first: 0.35,
          conversion_from_previous: 0.7,
          median_seconds_from_previous: 6_000,
        },
      ],
    },
    {
      value: null,
      is_other: true,
      steps: [
        {
          event: "Cart Viewed",
          count: 400,
          conversion_from_first: 1,
          conversion_from_previous: 1,
          median_seconds_from_previous: null,
        },
        {
          event: "Checkout Started",
          count: 100,
          conversion_from_first: 0.25,
          conversion_from_previous: 0.25,
          median_seconds_from_previous: 120,
        },
        {
          event: "Order Created",
          count: 40,
          conversion_from_first: 0.1,
          conversion_from_previous: 0.4,
          median_seconds_from_previous: 9_000,
        },
      ],
    },
  ],
}

export const retentionResult: RetentionResult = {
  cohorts: [
    { start: "2026-11-01", size: 200, values: [200, 80, 50] },
    { start: "2026-11-02", size: 100, values: [100, 20] },
    { start: "2026-11-03", size: 50, values: [50] },
  ],
}

export const personSummaries: PersonSummary[] = [
  {
    person_id: "5a2b7c1e-1111-4222-8333-944455556666",
    user_id: "u_40210",
    first_seen: "2026-10-02T08:00:00Z",
    last_seen: "2026-11-29T03:59:00Z",
    event_count: 1204,
  },
  {
    person_id: "7b3c8d2f-2222-4333-8444-a55566667777",
    user_id: null,
    first_seen: "2026-11-28T10:00:00Z",
    last_seen: "2026-11-29T03:10:00Z",
    event_count: 12,
  },
]

export const person: Person = {
  person_id: "5a2b7c1e-1111-4222-8333-944455556666",
  user_id: "u_40210",
  anonymous_ids: [
    "c2b9e07a-928f-4125-ab13-bc76f8051ac3",
    "0f4c3b2a-0000-4000-8000-000000000042",
  ],
  first_seen: "2026-10-02T08:00:00Z",
  last_seen: "2026-11-29T03:59:00Z",
  event_count: 1204,
  properties: { plan: "pro" },
  last_context: {
    app: { version: "2.14.0", build: "214" },
    os: { name: "Android", version: "16" },
    locale: "id-ID",
  },
}
