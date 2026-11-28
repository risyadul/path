import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/heatmaps")({
  staticData: { title: "Heatmaps" },
  component: () => <h1>Heatmaps</h1>,
})
