import { insightsSearch } from "@/lib/insights-search"
import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/insights")({
  validateSearch: insightsSearch,
  staticData: { title: "Insights" },
  component: () => <h1>Insights</h1>,
})
