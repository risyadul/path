import * as z from "zod/mini"

const isoDate = z.catch(z.optional(z.iso.date()), undefined)
const granularitySchema = z.enum(["hour", "day", "week", "month"])

type InsightsSearch = {
  from?: string
  to?: string
  granularity: z.output<typeof granularitySchema>
}

export const insightsSearch = z.pipe(
  z.object({
    from: isoDate,
    to: isoDate,
    granularity: z.catch(z.optional(granularitySchema), "day"),
  }),
  z.transform(({ from, to, granularity = "day" }): InsightsSearch => {
    if (from && to && from <= to) return { from, to, granularity }

    // TanStack merges validated search with the incoming values.
    return { from: undefined, to: undefined, granularity }
  }),
)
