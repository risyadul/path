import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/users_/$userId")({
  staticData: { title: "User" },
  component: () => <h1>User</h1>,
})
