import { createFileRoute } from "@tanstack/react-router"

export const Route = createFileRoute("/_app/data")({
  staticData: { title: "Data" },
  component: () => <h1>Data</h1>,
})
