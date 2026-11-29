import {
  formatBucket,
  formatCompact,
  formatNumber,
} from "@/features/analysis/format"
import type { Granularity } from "@/lib/api/analysis"
import type { InsightsRow } from "@/features/insights/rows"
import type { ChartType } from "@/features/insights/insights-search"
import type { ChartOption, ChartTheme } from "./types"

const escapeHtml = (text: string) =>
  text.replace(/[&<>"']/g, (char) => `&#${String(char.charCodeAt(0))};`)

export const seriesColor = (theme: ChartTheme, row: InsightsRow) =>
  theme.series[row.colorIndex % theme.series.length] ?? theme.text

type TooltipParam = { seriesIndex: number; dataIndex: number }

/** Swatch classes in index.css, one per --chart-N token. */
const CSS_SWATCHES = 8

/**
 * ECharts option for the Insights chart. Pure: the same rows, settings and
 * theme always give the same option. Previous-period series are drawn
 * dashed (line) or faded (bar) in the colour of their current series.
 */
export function insightsChartOption({
  rows,
  hidden,
  chart,
  granularity,
  theme,
}: {
  rows: readonly InsightsRow[]
  hidden: ReadonlySet<string>
  chart: ChartType
  granularity: Granularity
  theme: ChartTheme
}): ChartOption {
  const visible = rows.filter((row) => !hidden.has(row.key))
  const buckets = rows[0]?.points.map(({ t }) => t) ?? []

  type Drawn = { row: InsightsRow; previous: boolean }
  const drawn: Drawn[] = visible.flatMap((row) => [
    { row, previous: false },
    ...(row.previous ? [{ row, previous: true }] : []),
  ])

  const series = drawn.map(({ row, previous }) => {
    const color = seriesColor(theme, row)
    const points = previous ? (row.previous?.points ?? []) : row.points
    const data = buckets.map((_, index) => points[index]?.v ?? 0)
    const name = previous ? `${row.name} (previous period)` : row.name
    if (chart === "bar") {
      return {
        type: "bar",
        name,
        data,
        itemStyle: { color, opacity: previous ? 0.35 : 1, borderRadius: 0 },
        barMaxWidth: 18,
        emphasis: { focus: "series" },
      }
    }
    return {
      type: "line",
      name,
      data,
      color,
      showSymbol: buckets.length <= 1,
      symbolSize: 5,
      lineStyle: {
        width: previous ? 1.25 : 1.75,
        type: previous ? [4, 3] : "solid",
        opacity: previous ? 0.7 : 1,
      },
      emphasis: { focus: "series", lineStyle: { width: 2.25 } },
      animationDuration: 240,
    }
  })

  const axisLabel = {
    color: theme.textMuted,
    fontFamily: theme.fontMono,
    fontSize: 11,
  }

  return {
    animation: true,
    animationDuration: 240,
    textStyle: { fontFamily: theme.fontSans, color: theme.text },
    grid: { left: 8, right: 16, top: 12, bottom: 8, containLabel: true },
    xAxis: {
      type: "category",
      boundaryGap: chart === "bar",
      data: buckets.map((t) => formatBucket(t, granularity)),
      axisLine: { lineStyle: { color: theme.ruleStrong } },
      axisTick: { show: false },
      axisLabel: { ...axisLabel, hideOverlap: true },
    },
    yAxis: {
      type: "value",
      splitNumber: 4,
      axisLabel: {
        ...axisLabel,
        formatter: (value: number) => formatCompact(value),
      },
      splitLine: { lineStyle: { color: theme.rule } },
    },
    tooltip: {
      trigger: "axis",
      confine: true,
      className: "chart-tooltip",
      backgroundColor: theme.surfaceRaised,
      borderColor: theme.ruleStrong,
      borderWidth: 1,
      padding: [8, 10],
      extraCssText:
        "box-shadow: 0 12px 32px -12px rgb(0 0 0 / 0.3); border-radius: 4px;",
      textStyle: {
        color: theme.text,
        fontFamily: theme.fontSans,
        fontSize: 12,
      },
      axisPointer: {
        type: chart === "bar" ? "shadow" : "line",
        lineStyle: { color: theme.ruleStrong },
        shadowStyle: { color: theme.rule, opacity: 0.4 },
      },
      formatter: (params: TooltipParam[] | TooltipParam) => {
        const list = Array.isArray(params) ? params : [params]
        const index = list[0]?.dataIndex ?? 0
        const bucket = buckets[index]
        const lines = list.flatMap(({ seriesIndex, dataIndex }) => {
          const item = drawn[seriesIndex]
          if (!item) return []
          const points = item.previous
            ? item.row.previous?.points
            : item.row.points
          const value = points?.[dataIndex]?.v ?? 0
          const swatchClass = [
            "chart-tooltip-swatch",
            `chart-swatch-${String((item.row.colorIndex % CSS_SWATCHES) + 1)}`,
            ...(item.previous ? ["chart-tooltip-swatch-previous"] : []),
          ].join(" ")
          const label = item.previous
            ? `${item.row.letter} previous`
            : `${item.row.letter} · ${item.row.name}`
          return [
            `<div class="chart-tooltip-row"><span class="chart-tooltip-label"><i class="${swatchClass}"></i>${escapeHtml(label)}</span><span class="chart-tooltip-value">${escapeHtml(formatNumber(value))}</span></div>`,
          ]
        })
        const heading = bucket
          ? escapeHtml(formatBucket(bucket, granularity))
          : ""
        return `<div class="chart-tooltip-heading">${heading}</div>${lines.join("")}`
      },
    },
    series,
  }
}

/** One-sentence summary of the chart for screen readers. */
export function describeInsightsChart({
  rows,
  hidden,
  chart,
  rangeText,
  granularity,
}: {
  rows: readonly InsightsRow[]
  hidden: ReadonlySet<string>
  chart: ChartType
  rangeText: string
  granularity: Granularity
}): string {
  const visible = rows.filter((row) => !hidden.has(row.key))
  const kind = chart === "bar" ? "Bar chart" : "Line chart"
  const totals = visible
    .slice(0, 5)
    .map((row) => `${row.letter} ${row.name}: ${formatNumber(row.total)}`)
    .join("; ")
  const more =
    visible.length > 5 ? `; and ${String(visible.length - 5)} more` : ""
  return `${kind} of ${String(visible.length)} series by ${granularity}, ${rangeText}. Totals: ${totals}${more}. The table below lists every value.`
}
