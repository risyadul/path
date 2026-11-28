import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/settings")({
  staticData: { title: "Settings" },
  component: () => <h1>Settings</h1>,
})
