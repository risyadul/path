import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/live")({
  staticData: { title: "Live" },
  component: () => <h1>Live events</h1>,
})
