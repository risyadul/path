import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/replays_/$sessionId")({
  staticData: { title: "Replay" },
  component: () => <h1>Replay</h1>,
})
