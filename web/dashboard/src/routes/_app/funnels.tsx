import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/funnels")({
  staticData: { title: "Funnels" },
  component: () => <h1>Funnels</h1>,
})
