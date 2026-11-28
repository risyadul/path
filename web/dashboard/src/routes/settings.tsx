import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/settings")({
  staticData: { title: "Settings" },
  component: () => <h1>Settings</h1>,
})
