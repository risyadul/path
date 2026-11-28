import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/replays")({
  staticData: { title: "Replays" },
  component: () => <h1>Replays</h1>,
})
