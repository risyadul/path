/*
 * The ECharts runtime, loaded on demand by `Chart`. Only the line and bar
 * charts, their grid/tooltip components and the SVG renderer are bundled.
 */
import { BarChart, LineChart } from "echarts/charts"
import { GridComponent, TooltipComponent } from "echarts/components"
import * as echarts from "echarts/core"
import { SVGRenderer } from "echarts/renderers"
import type { ChartOption } from "./types"

echarts.use([LineChart, BarChart, GridComponent, TooltipComponent, SVGRenderer])

export type ChartHandle = {
  update: (option: ChartOption) => void
  resize: () => void
  dispose: () => void
}

export function mountChart(element: HTMLElement): ChartHandle {
  const chart = echarts.init(element, null, { renderer: "svg" })
  return {
    update: (option) => {
      chart.setOption(option as echarts.EChartsCoreOption, { notMerge: true })
    },
    resize: () => {
      chart.resize()
    },
    dispose: () => {
      chart.dispose()
    },
  }
}
