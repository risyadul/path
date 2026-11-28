import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/users_/$userId")({
  staticData: { title: "User" },
  component: () => <h1>User</h1>,
})
