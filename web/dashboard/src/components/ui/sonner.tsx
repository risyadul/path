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
  "--normal-bg-hover": "var(--surface)",
  "--normal-text": "var(--text)",
  "--normal-border": "var(--border)",
  "--normal-border-hover": "var(--accent)",
  "--gray2": "var(--surface)",
  "--gray5": "var(--border)",
  "--border-radius": "var(--radius)",
  "--success-bg": "var(--surface-raised)",
  "--success-border": "var(--border)",
  "--success-text": "var(--success)",
  "--info-bg": "var(--surface-raised)",
  "--info-border": "var(--border)",
  "--info-text": "var(--text)",
  "--warning-bg": "var(--surface-raised)",
  "--warning-border": "var(--border)",
  "--warning-text": "var(--warning)",
  "--error-bg": "var(--surface-raised)",
  "--error-border": "var(--border)",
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
