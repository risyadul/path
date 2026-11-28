import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/funnels")({
  staticData: { title: "Funnels" },
  component: () => <h1>Funnels</h1>,
})
