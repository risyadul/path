import { buildRows } from "@/features/insights/rows"
import { insightsResult, insightsWithCompare, points } from "@/test/fixtures"
import { describe, expect, it } from "vitest"
import { describeInsightsChart, insightsChartOption } from "./insights-option"
import type { ChartTheme } from "./types"

const theme: ChartTheme = {
  series: ["rgb(1, 1, 1)", "rgb(2, 2, 2)", "rgb(3, 3, 3)"],
  text: "rgb(10, 10, 10)",
  textMuted: "rgb(20, 20, 20)",
  rule: "rgb(30, 30, 30)",
  ruleStrong: "rgb(40, 40, 40)",
  surfaceRaised: "rgb(250, 250, 250)",
  fontSans: "Plex Sans",
  fontMono: "Plex Mono",
}

const requested = [
  { event: "Order Created", measure: "total" },
  { event: "Cart Viewed", measure: "uniques" },
] as const

type Series = {
  type: string
  name: string
  data: number[]
  color?: string
  lineStyle?: { type: unknown }
  itemStyle?: { opacity: number }
}
type Option = {
  series: Series[]
  xAxis: { data: string[]; boundaryGap: boolean }
  yAxis: { axisLabel: { formatter: (value: number) => string } }
  tooltip: {
    formatter: (params: { seriesIndex: number; dataIndex: number }[]) => string
  }
}

describe("Insights chart option", () => {
  it("draws one line per row in the theme palette", () => {
    const rows = buildRows(insightsResult, requested, false)
    const option = insightsChartOption({
      rows,
      hidden: new Set(),
      chart: "line",
      granularity: "day",
      theme,
    }) as unknown as Option

    expect(option.xAxis.data).toEqual(["Nov 1", "Nov 2", "Nov 3", "Nov 4"])
    expect(option.xAxis.boundaryGap).toBe(false)
    expect(
      option.series.map(({ type, name, data, color }) => ({
        type,
        name,
        data,
        color,
      })),
    ).toEqual([
      {
        type: "line",
        name: "Order Created · Total events",
        data: [10, 20, 30, 40],
        color: "rgb(1, 1, 1)",
      },
      {
        type: "line",
        name: "Cart Viewed · Unique users",
        data: [5, 15, 25, 25],
        color: "rgb(2, 2, 2)",
      },
    ])
    expect(option.yAxis.axisLabel.formatter(12_500)).toBe("12.5K")
  })

  it("draws bars, leaves hidden rows out and adds faded previous-period twins", () => {
    const rows = buildRows(insightsWithCompare, requested, false)
    const first = rows[0]?.key ?? ""
    const option = insightsChartOption({
      rows,
      hidden: new Set([first]),
      chart: "bar",
      granularity: "week",
      theme,
    }) as unknown as Option

    expect(option.xAxis.boundaryGap).toBe(true)
    expect(
      option.series.map(({ name, itemStyle }) => [name, itemStyle?.opacity]),
    ).toEqual([
      ["Cart Viewed · Unique users", 1],
      ["Cart Viewed · Unique users (previous period)", 0.35],
    ])
    expect(option.xAxis.data[0]).toBe("Wk of Nov 1")
  })

  it("dashes previous-period lines", () => {
    const rows = buildRows(insightsWithCompare, requested, false)
    const option = insightsChartOption({
      rows,
      hidden: new Set(),
      chart: "line",
      granularity: "day",
      theme,
    }) as unknown as Option
    expect(option.series.map(({ lineStyle }) => lineStyle?.type)).toEqual([
      "solid",
      [4, 3],
      "solid",
      [4, 3],
    ])
  })

  it("escapes event names in the tooltip", () => {
    const rows = buildRows(
      {
        series: [
          {
            label: "x",
            event: "<img src=x onerror=alert(1)>",
            measure: "total",
            total: 3,
            points: points([1, 2]),
          },
        ],
        compare: null,
      },
      [{ event: "<img src=x onerror=alert(1)>", measure: "total" }],
      false,
    )
    const option = insightsChartOption({
      rows,
      hidden: new Set(),
      chart: "line",
      granularity: "day",
      theme,
    }) as unknown as Option
    const html = option.tooltip.formatter([{ seriesIndex: 0, dataIndex: 1 }])
    expect(html).not.toContain("<img")
    expect(html).toContain("&#60;img")
    expect(html).toContain("Nov 2")
  })

  it("styles the tooltip with classes, which the CSP allows, not inline styles", () => {
    const rows = buildRows(insightsWithCompare, requested, false)
    const option = insightsChartOption({
      rows,
      hidden: new Set(),
      chart: "line",
      granularity: "day",
      theme,
    }) as unknown as Option & { tooltip: { className: string } }
    const html = option.tooltip.formatter([
      { seriesIndex: 0, dataIndex: 0 },
      { seriesIndex: 1, dataIndex: 0 },
      { seriesIndex: 2, dataIndex: 0 },
    ])
    expect(html).not.toMatch(/style=/)
    expect(option.tooltip.className).toBe("chart-tooltip")
    expect(html).toContain('class="chart-tooltip-swatch chart-swatch-1"')
    expect(html).toContain(
      'class="chart-tooltip-swatch chart-swatch-1 chart-tooltip-swatch-previous"',
    )
    expect(html).toContain('class="chart-tooltip-swatch chart-swatch-2"')
  })

  it("labels breakdown rows and matches them to their series letter", () => {
    const rows = buildRows(
      {
        series: [
          {
            label: "a",
            event: "Order Created",
            measure: "total",
            breakdown_value: "Android",
            total: 5,
            points: points([5]),
          },
          {
            label: "b",
            event: "Order Created",
            measure: "total",
            breakdown_value: null,
            is_other: true,
            total: 1,
            points: points([1]),
          },
          {
            label: "b2",
            event: "Order Created",
            measure: "total",
            // A real value that happens to look like the old placeholder.
            breakdown_value: "$other",
            total: 1,
            points: points([1]),
          },
          {
            label: "c",
            event: "Order Created",
            measure: "total",
            breakdown_value: null,
            total: 1,
            points: points([1]),
          },
          {
            label: "d",
            event: "Cart Viewed",
            measure: "uniques",
            breakdown_value: "Android",
            total: 2,
            points: points([2]),
          },
        ],
      },
      requested,
      true,
    )
    expect(rows.map(({ letter, name }) => `${letter} ${name}`)).toEqual([
      "A Order Created · Total events · Android",
      "A Order Created · Total events · Other values",
      "A Order Created · Total events · $other",
      "A Order Created · Total events · (not set)",
      "B Cart Viewed · Unique users · Android",
    ])
  })

  it("summarises the chart for screen readers", () => {
    const rows = buildRows(insightsResult, requested, false)
    expect(
      describeInsightsChart({
        rows,
        hidden: new Set(),
        chart: "line",
        rangeText: "Nov 1 – Nov 4, 2026",
        granularity: "day",
      }),
    ).toBe(
      "Line chart of 2 series by day, Nov 1 – Nov 4, 2026. Totals: A Order Created · Total events: 100; B Cart Viewed · Unique users: 70. The table below lists every value.",
    )
  })
})
