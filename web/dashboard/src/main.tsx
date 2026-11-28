import { RouterProvider } from "@tanstack/react-router"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { createDashboardQueryClient } from "./lib/query-client"
import { createDashboardRouter } from "./router"
import "./styles/index.css"

const container = document.getElementById("root")

if (!container) {
  throw new Error("Dashboard root element is missing")
}

const router = createDashboardRouter(createDashboardQueryClient())

createRoot(container).render(
  <StrictMode>
    <RouterProvider router={router} />
  </StrictMode>,
)
