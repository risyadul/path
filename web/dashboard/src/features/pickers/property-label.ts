import type { PropertyRef } from "@/lib/api/analysis"

/** Readable names for the device and app columns every event carries. */
const CONTEXT_LABELS: Partial<Record<string, string>> = {
  app_version: "App version",
  os_name: "OS",
  os_version: "OS version",
  device_model: "Device model",
  device_manufacturer: "Device maker",
  network_type: "Network",
  locale: "Locale",
  screen_name: "Screen",
  sdk_version: "SDK version",
}

export function propertyLabel({ kind, key }: PropertyRef): string {
  return kind === "context" ? (CONTEXT_LABELS[key] ?? key) : key
}

export const propertyId = ({ kind, key }: PropertyRef) => `${kind}:${key}`
