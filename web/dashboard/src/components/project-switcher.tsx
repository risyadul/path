import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import type { Project } from "@/lib/api/schemas"
import { useNavigate } from "@tanstack/react-router"
import { ChevronsUpDownIcon } from "lucide-react"

export function ProjectSwitcher({
  projects,
  current,
}: {
  projects: readonly Project[]
  current: Project
}) {
  const navigate = useNavigate()

  return (
    <DropdownMenu>
      <DropdownMenuTrigger className="grid w-full cursor-pointer grid-cols-[1fr_auto] items-center gap-x-2 rounded-sm border border-rule-strong bg-surface-raised px-2 py-1 text-left transition-colors duration-(--duration-fast) hover:border-border data-[state=open]:border-border">
        <span className="caps">Project</span>
        <span className="col-start-1 truncate font-medium">{current.name}</span>
        <ChevronsUpDownIcon
          aria-hidden="true"
          className="col-start-2 row-span-2 row-start-1 size-3.5 text-text-muted"
        />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        className="w-(--radix-dropdown-menu-trigger-width) min-w-56"
      >
        <DropdownMenuLabel>Switch project</DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={current.id}
          onValueChange={(project) => {
            void navigate({
              to: ".",
              search: (previous) => ({ ...previous, project }),
            })
          }}
        >
          {projects.map((project) => (
            <DropdownMenuRadioItem key={project.id} value={project.id}>
              <span className="truncate">{project.name}</span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
