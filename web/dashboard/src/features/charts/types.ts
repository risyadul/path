/** A plain ECharts option object; built by pure functions so it can be tested without a DOM. */
export type ChartOption = Record<string, unknown>

/** Colours and fonts resolved from the design tokens for the current theme. */
export type ChartTheme = {
  series: readonly string[]
  text: string
  textMuted: string
  rule: string
  ruleStrong: string
  surfaceRaised: string
  fontSans: string
  fontMono: string
}
