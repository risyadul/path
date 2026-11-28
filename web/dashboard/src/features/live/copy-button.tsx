import { Button } from "@/components/ui/button"
import { CopyIcon } from "lucide-react"
import { toast } from "sonner"

export function CopyButton({ value, label }: { value: string; label: string }) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-xs"
      aria-label={label}
      title={label}
      onClick={() => {
        navigator.clipboard.writeText(value).then(
          () => toast.success("Copied"),
          () =>
            toast.error("Couldn't copy. Select the text and copy it instead."),
        )
      }}
    >
      <CopyIcon />
    </Button>
  )
}
