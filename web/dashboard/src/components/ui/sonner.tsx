import { cn } from "@/lib/utils"
import type { CSSProperties } from "react"
import {
  CircleCheckIcon,
  InfoIcon,
  Loader2Icon,
  OctagonXIcon,
  TriangleAlertIcon,
} from "lucide-react"
import { Toaster as Sonner, type ToasterProps } from "sonner"

const tokenStyles: CSSProperties & Record<`--${string}`, string> = {
  "--normal-bg": "var(--surface-raised)",
  "--normal-bg-hover": "var(--surface-hover)",
  "--normal-text": "var(--text)",
  "--normal-border": "var(--rule-strong)",
  "--normal-border-hover": "var(--border)",
  "--gray2": "var(--surface)",
  "--gray5": "var(--rule-strong)",
  "--border-radius": "var(--radius)",
  "--success-bg": "var(--live-tint)",
  "--success-border": "var(--rule-strong)",
  "--success-text": "var(--success)",
  "--info-bg": "var(--surface-raised)",
  "--info-border": "var(--rule-strong)",
  "--info-text": "var(--text)",
  "--warning-bg": "var(--warning-tint)",
  "--warning-border": "var(--rule-strong)",
  "--warning-text": "var(--warning)",
  "--error-bg": "var(--danger-tint)",
  "--error-border": "var(--rule-strong)",
  "--error-text": "var(--danger)",
}

function Toaster({ className, style, ...props }: ToasterProps) {
  return (
    <Sonner
      icons={{
        success: <CircleCheckIcon className="size-4" />,
        info: <InfoIcon className="size-4" />,
        warning: <TriangleAlertIcon className="size-4" />,
        error: <OctagonXIcon className="size-4" />,
        loading: <Loader2Icon className="size-4 motion-safe:animate-spin" />,
      }}
      {...props}
      className={cn("path-toaster", className)}
      style={{ ...tokenStyles, ...style }}
    />
  )
}

export { Toaster }
