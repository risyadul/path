import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/replays_/$sessionId")({
  staticData: { title: "Replay" },
  component: () => <h1>Replay</h1>,
})
