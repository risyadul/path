import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Separator } from "@/components/ui/separator"
import { Toaster } from "@/components/ui/sonner"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { act, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { toast } from "sonner"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

beforeEach(() => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn()
      unobserve = vi.fn()
      disconnect = vi.fn()
    },
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it("opens a labelled dialog with the keyboard and returns focus when dismissed", async () => {
  const user = userEvent.setup()
  render(
    <Dialog>
      <DialogTrigger asChild>
        <Button>Open</Button>
      </DialogTrigger>
      <DialogContent>
        <DialogTitle>Dialog</DialogTitle>
        <DialogDescription>Dialog description</DialogDescription>
        <label htmlFor="value">Value</label>
        <Input id="value" />
      </DialogContent>
    </Dialog>,
  )

  await user.tab()
  await user.keyboard("{Enter}")
  expect(
    await screen.findByRole("dialog", { name: "Dialog" }),
  ).toBeInTheDocument()
  expect(screen.getByRole("textbox", { name: "Value" })).toHaveFocus()

  await user.keyboard("{Escape}")
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
  expect(screen.getByRole("button", { name: "Open" })).toHaveFocus()
})

it("moves between tabs and renders the corresponding scrollable panel", async () => {
  const user = userEvent.setup()
  render(
    <Tabs defaultValue="one">
      <TabsList aria-label="Examples">
        <TabsTrigger value="one">One</TabsTrigger>
        <TabsTrigger value="two">Two</TabsTrigger>
      </TabsList>
      <TabsContent value="one">First panel</TabsContent>
      <TabsContent value="two">
        <ScrollArea>
          <Separator decorative={false} />
          Second panel
        </ScrollArea>
      </TabsContent>
    </Tabs>,
  )

  await user.tab()
  await user.keyboard("{ArrowRight}")
  expect(screen.getByRole("tabpanel", { name: "Two" })).toHaveTextContent(
    "Second panel",
  )
  expect(screen.getByRole("separator")).toBeInTheDocument()
})

it("opens a popover and a menu with keyboard input", async () => {
  const user = userEvent.setup()
  render(
    <>
      <Popover>
        <PopoverTrigger>Open popover</PopoverTrigger>
        <PopoverContent aria-label="Popover">Popover content</PopoverContent>
      </Popover>
      <DropdownMenu>
        <DropdownMenuTrigger>Open menu</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem>Menu item</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>,
  )

  await user.tab()
  await user.keyboard("{Enter}")
  expect(
    await screen.findByRole("dialog", { name: "Popover" }),
  ).toBeInTheDocument()

  await user.keyboard("{Escape}")
  await user.tab()
  await user.keyboard("{Enter}")
  expect(
    await screen.findByRole("menuitem", { name: "Menu item" }),
  ).toHaveFocus()
})

it("shows a tooltip on focus and renders a toast", async () => {
  const user = userEvent.setup()
  render(
    <>
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger>Help</TooltipTrigger>
          <TooltipContent>Tooltip text</TooltipContent>
        </Tooltip>
      </TooltipProvider>
      <Toaster />
    </>,
  )

  await user.tab()
  expect(await screen.findByRole("tooltip")).toHaveTextContent("Tooltip text")

  act(() => {
    toast("Toast text")
  })
  expect(await screen.findByText("Toast text")).toBeInTheDocument()
})
