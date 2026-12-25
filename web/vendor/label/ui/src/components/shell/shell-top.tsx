import { Bell, Menu, Search, X } from "lucide-react"
import { use, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { CountBadge } from "../count-badge"
import { SidebarPlaceContext, type ShellMenu } from "./shell-context"

export interface InboxButtonLabels {
  inboxLabel: (count: number) => string
}

export const inboxButtonLabels: InboxButtonLabels = {
  inboxLabel: (count) =>
    count > 0 ? `Inbox, ${count} ${count === 1 ? "thing needs" : "things need"} you` : "Inbox, nothing needs you",
}

export interface InboxButtonProps
  extends Omit<ComponentProps<"button">, "children" | "aria-label">, Partial<InboxButtonLabels> {
  count?: number
  size?: "md" | "lg"
}

function InboxButton({
  count = 0,
  size = "md",
  inboxLabel = inboxButtonLabels.inboxLabel,
  className,
  ...props
}: InboxButtonProps) {
  const whole = Number.isFinite(count) ? Math.max(0, Math.floor(count)) : 0
  const label = inboxLabel(whole)
  return (
    <button
      type="button"
      data-slot="inbox-button"
      aria-label={label}
      title={label}
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-muted-foreground not-disabled:hover:bg-hover not-disabled:hover:text-foreground data-[state=open]:bg-selected disabled:opacity-45 large:min-h-9 [&>svg]:size-4",
        size === "lg" ? "min-h-9 min-w-9 justify-center rounded-lg px-2" : "min-h-7 rounded-md-plus px-1.5",
        className,
      )}
      {...props}
    >
      <Bell aria-hidden />
      <CountBadge count={whole} label={label} tone="agent" />
    </button>
  )
}

export interface MenuButtonProps {
  menu: ShellMenu
}

function MenuButton({ menu }: MenuButtonProps) {
  return (
    <IconButton
      ref={menu.button}
      size="lg"
      label={menu.label}
      aria-haspopup="dialog"
      aria-expanded={menu.open}
      onClick={menu.show}
    >
      <Menu aria-hidden />
    </IconButton>
  )
}

interface TopParts {
  mark: ReactNode
  homeHref?: string
  onHome?: ComponentProps<"a">["onClick"]
  homeLabel?: string
  onSearch: () => void
  searchLabel?: string
  searchShortcut?: string
  inbox?: ReactNode
}

function HomeMark({ mark, href, onHome, label }: Pick<TopParts, "mark" | "onHome"> & { href: string; label: string }) {
  return (
    <a
      data-slot="shell-home"
      href={href}
      onClick={onHome}
      aria-label={label}
      title={label}
      className="grid size-8 shrink-0 place-items-center rounded-md-plus hover:bg-hover large:size-9"
    >
      {mark}
    </a>
  )
}

const quietText = "large:w-9 large:px-0 large:[&_[data-slot=icon-button-label]]:hidden"

export interface SidebarTopLabels {
  homeLabel: string
  searchLabel: string
  closeLabel: string
}

export const sidebarTopLabels: SidebarTopLabels = {
  homeLabel: "Home",
  searchLabel: "Search",
  closeLabel: "Close menu",
}

export interface SidebarTopProps extends Omit<ComponentProps<"div">, "children">, TopParts {
  modes?: ReactNode
  closeLabel?: string
}

function SidebarTop({
  mark,
  homeHref = "/",
  onHome,
  homeLabel = sidebarTopLabels.homeLabel,
  onSearch,
  searchLabel = sidebarTopLabels.searchLabel,
  searchShortcut,
  inbox,
  modes,
  closeLabel = sidebarTopLabels.closeLabel,
  className,
  ...props
}: SidebarTopProps) {
  const { drawer, close } = use(SidebarPlaceContext)
  const search = () => {
    close()
    onSearch()
  }
  return (
    <div
      data-slot="sidebar-top"
      className={cn("flex min-w-0 flex-1 flex-wrap items-center gap-1", className)}
      {...props}
    >
      <HomeMark mark={mark} href={homeHref} onHome={onHome} label={homeLabel} />
      <span aria-hidden className="flex-1" />
      <IconButton label={searchLabel} aria-keyshortcuts={searchShortcut} onClick={search} className={quietText}>
        <Search aria-hidden />
      </IconButton>
      {inbox}
      {modes}
      {drawer && (
        <IconButton label={closeLabel} onClick={close} className={quietText}>
          <X aria-hidden />
        </IconButton>
      )}
    </div>
  )
}

export interface ShellBarLabels {
  homeLabel: string
  searchLabel: string
}

export const shellBarLabels: ShellBarLabels = {
  homeLabel: "Home",
  searchLabel: "Search",
}

export interface ShellBarProps extends Omit<ComponentProps<"div">, "children">, TopParts {}

function ShellBar({
  mark,
  homeHref = "/",
  onHome,
  homeLabel = shellBarLabels.homeLabel,
  onSearch,
  searchLabel = shellBarLabels.searchLabel,
  searchShortcut,
  inbox,
  className,
  ...props
}: ShellBarProps) {
  return (
    <div data-slot="shell-bar" className={cn("flex min-w-0 flex-1 items-center gap-1", className)} {...props}>
      <HomeMark mark={mark} href={homeHref} onHome={onHome} label={homeLabel} />
      <span aria-hidden className="flex-1" />
      <IconButton
        size="lg"
        label={searchLabel}
        aria-keyshortcuts={searchShortcut}
        onClick={onSearch}
        className={quietText}
      >
        <Search aria-hidden />
      </IconButton>
      {inbox}
    </div>
  )
}

export { InboxButton, MenuButton, ShellBar, SidebarTop }
