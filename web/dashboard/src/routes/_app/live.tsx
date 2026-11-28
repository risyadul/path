import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/live")({
  staticData: { title: "Live" },
  component: () => <h1>Live</h1>,
})
