import * as z from "zod/mini"
import { apiRequest, projectPath } from "./index"
import { parseEach } from "./schemas"

export const REPORT_KINDS = ["insights", "funnels", "retention"] as const
export type ReportKind = (typeof REPORT_KINDS)[number]

const reportSchema = z.looseObject({
  id: z.string(),
  name: z.string(),
  kind: z.string(),
  query: z.record(z.string(), z.unknown()),
  updated_at: z.string(),
})
export type SavedReport = z.infer<typeof reportSchema>

const reportsSchema = z.looseObject({ reports: z.array(z.unknown()) })

export type ReportInput = {
  name: string
  kind: ReportKind
  query: Record<string, unknown>
}

export const reportsQueryKey = (projectId: string) =>
  ["reports", projectId] as const

export function fetchReports(
  projectId: string,
  { signal }: { signal?: AbortSignal } = {},
): Promise<SavedReport[]> {
  return apiRequest(`${projectPath(projectId)}/reports`, {
    signal,
    decode: (body) =>
      parseEach(reportSchema, reportsSchema.parse(body).reports),
  })
}

export function createReport(
  projectId: string,
  input: ReportInput,
): Promise<SavedReport> {
  return apiRequest(`${projectPath(projectId)}/reports`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
    decode: (body) => reportSchema.parse(body),
  })
}

export function updateReport(
  projectId: string,
  reportId: string,
  input: ReportInput,
): Promise<SavedReport> {
  return apiRequest(
    `${projectPath(projectId)}/reports/${encodeURIComponent(reportId)}`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
      decode: (body) => reportSchema.parse(body),
    },
  )
}
