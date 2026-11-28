import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/users")({
  staticData: { title: "Users" },
  component: () => <h1>Users</h1>,
})
