import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/retention")({
  staticData: { title: "Retention" },
  component: () => <h1>Retention</h1>,
})
