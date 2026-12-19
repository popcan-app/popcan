import { Ban, Ellipsis, LayoutGrid } from "lucide-react"
import { useId, useMemo, useState, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "../context-menu"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "../dropdown-menu"
import { Empty } from "../empty"
import { Skeleton } from "../skeleton"
import { AppIcon } from "./app-icon"
import { isGridKey, nextTile } from "./grid-nav"
import { visibleSections, type LauncherActivityTone, type LauncherApp, type LauncherSection } from "./launcher-order"
import { tileActions, type LauncherHandlers, type LauncherLabels, type TileAction } from "./tile-actions"

export const launcherGridLabels: LauncherLabels = {
  open: "Open",
  stop: "Stop",
  uninstall: "Uninstall",
  block: "Block",
  unblock: "Unblock",
  running: "Running",
  blocked: "Blocked",
  more: (name) => `More for ${name}`,
  hiddenTiles: (count) => `${count} more`,
  showAll: "Show all",
  empty: "No apps",
}

const tileSelector = '[data-slot="launcher-tile"]'

const chipTones: Record<LauncherActivityTone, string> = {
  agent: "bg-agent-soft text-agent",
  primary: "bg-primary-soft text-primary",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
}

export type LauncherGridVariant = "panel" | "screen"

const gridClasses: Record<LauncherGridVariant, string> = {
  panel: "grid min-w-0 grid-cols-[repeat(auto-fill,minmax(5.5rem,1fr))] gap-1",
  screen: "grid min-w-0 gap-x-1.5 gap-y-3.5",
}

const tileClasses: Record<LauncherGridVariant, string> = {
  panel: "gap-1.5 rounded-xl px-1 pt-2.5 pb-2 not-disabled:hover:bg-hover data-[state=open]:bg-selected",
  screen: "gap-1.25 rounded-lg py-1 not-disabled:hover:bg-stage-foreground/10 data-[state=open]:bg-stage-foreground/15",
}

const labelClasses: Record<LauncherGridVariant, string> = {
  panel: "text-xs",
  screen: "text-2xs",
}

const maxColumns = 12

function columnStyle(variant: LauncherGridVariant, columns: number | undefined) {
  if (variant !== "screen") return undefined
  const count = Math.min(maxColumns, Math.max(1, Math.floor(Number.isFinite(columns) ? (columns ?? 4) : 4)))
  return { gridTemplateColumns: `repeat(${count}, minmax(0, 1fr))` }
}

function moveFocus(event: KeyboardEvent<HTMLDivElement>) {
  if (!isGridKey(event.key) || event.altKey || event.ctrlKey || event.metaKey) return
  const tiles = [...event.currentTarget.querySelectorAll<HTMLElement>(tileSelector)]
  const from = tiles.findIndex((tile) => tile === document.activeElement)
  if (from === -1) return
  event.preventDefault()
  const rects = tiles.map((tile) => {
    const box = tile.getBoundingClientRect()
    return { x: box.left, y: box.top, width: box.width, height: box.height }
  })
  const next = nextTile(rects, from, event.key)
  if (next !== from) tiles[next]?.focus()
}

function ActivityChip({ label, tone = "agent" }: { label: string; tone?: LauncherActivityTone }) {
  return (
    <span
      data-slot="launcher-tile-activity"
      className={cn(
        "inline-flex min-h-4.5 max-w-full min-w-0 items-center gap-1 rounded-full px-1.5 text-2xs font-medium",
        chipTones[tone],
      )}
    >
      <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-current motion-safe:animate-pulse" />
      <span className="truncate" dir="auto" title={label}>
        {label}
      </span>
    </span>
  )
}

function TileBadge({ app }: { app: LauncherApp }) {
  if (app.blocked) {
    return (
      <span className="grid size-4 place-items-center rounded-full bg-danger text-danger-foreground ring-2 ring-background [&_svg]:size-2.5">
        <Ban aria-hidden />
      </span>
    )
  }
  if (app.running) return <span className="block size-2.5 rounded-full bg-ok ring-2 ring-background" />
  return null
}

interface TileProps {
  app: LauncherApp
  variant: LauncherGridVariant
  active: boolean
  actions: TileAction[]
  labels: LauncherLabels
  onFocusTile: (id: string) => void
  onOpen?: (app: LauncherApp) => void
}

function LauncherTile({ app, variant, active, actions, labels, onFocusTile, onOpen }: TileProps) {
  const tabIndex = active ? 0 : -1
  const tile = (
    <button
      type="button"
      data-slot="launcher-tile"
      data-blocked={app.blocked || undefined}
      data-running={app.running || undefined}
      tabIndex={tabIndex}
      onFocus={() => onFocusTile(app.id)}
      onClick={() => onOpen?.(app)}
      className={cn(
        "flex size-full min-w-0 flex-col items-center text-center outline-hidden focus-visible:outline-2 focus-visible:outline-ring",
        tileClasses[variant],
      )}
    >
      <span className="relative shrink-0">
        <AppIcon
          name={app.name}
          src={app.src}
          color={app.color}
          size="lg"
          className={cn(app.blocked && "opacity-60 grayscale")}
        />
        <span aria-hidden className="absolute -end-1 -top-1 flex">
          <TileBadge app={app} />
        </span>
      </span>
      <span className={cn("w-full min-w-0 truncate", labelClasses[variant])} dir="auto" title={app.name}>
        {app.name}
      </span>
      {app.running && <span className="sr-only">{labels.running}</span>}
      {app.blocked && <span className="sr-only">{labels.blocked}</span>}
      {app.activity && <ActivityChip label={app.activity.label} tone={app.activity.tone} />}
    </button>
  )

  return (
    <li data-slot="launcher-tile-cell" className="group relative min-w-0">
      {actions.length > 0 ? (
        <ContextMenu>
          <ContextMenuTrigger asChild>{tile}</ContextMenuTrigger>
          <ContextMenuContent>
            {actions.map((action) => (
              <ActionItem key={action.id} action={action} kind="context" />
            ))}
          </ContextMenuContent>
        </ContextMenu>
      ) : (
        tile
      )}
      {actions.length > 0 && variant === "panel" && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <IconButton
              label={labels.more(app.name)}
              size="sm"
              variant="secondary"
              tabIndex={tabIndex}
              data-slot="launcher-tile-more"
              className="absolute end-1 top-1 opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100"
            >
              <Ellipsis aria-hidden />
            </IconButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {actions.map((action) => (
              <ActionItem key={action.id} action={action} kind="dropdown" />
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </li>
  )
}

function ActionItem({ action, kind }: { action: TileAction; kind: "context" | "dropdown" }) {
  const tone = action.danger ? "danger" : "default"
  if (kind === "context") {
    return (
      <>
        {action.separatorBefore && <ContextMenuSeparator />}
        <ContextMenuItem tone={tone} disabled={action.disabled} onSelect={action.run}>
          {action.label}
        </ContextMenuItem>
      </>
    )
  }
  return (
    <>
      {action.separatorBefore && <DropdownMenuSeparator />}
      <DropdownMenuItem tone={tone} disabled={action.disabled} onSelect={action.run}>
        {action.label}
      </DropdownMenuItem>
    </>
  )
}

const emptyIcon = <LayoutGrid />

export interface LauncherGridProps extends Omit<ComponentProps<"div">, "children">, LauncherHandlers {
  label: string
  sections: readonly LauncherSection[]
  maxTiles?: number
  onShowAll?: () => void
  loading?: boolean
  empty?: ReactNode
  labels?: Partial<LauncherLabels>
  variant?: LauncherGridVariant
  columns?: number
}

function LauncherGrid({
  label,
  sections,
  maxTiles = 120,
  onShowAll,
  loading = false,
  empty,
  labels: labelOverrides,
  variant = "panel",
  columns,
  onOpen,
  onStop,
  onUninstall,
  onBlockedChange,
  className,
  onKeyDown,
  ...props
}: LauncherGridProps) {
  const base = useId()
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const labels = useMemo(() => ({ ...launcherGridLabels, ...labelOverrides }), [labelOverrides])
  const capped = visibleSections(sections, maxTiles)
  const ids = capped.sections.flatMap((section) => section.apps.map((app) => app.id))
  const activeId = focusedId !== null && ids.includes(focusedId) ? focusedId : ids[0]
  const handlers = { onOpen, onStop, onUninstall, onBlockedChange }
  const gridClass = gridClasses[variant]
  const gridStyle = columnStyle(variant, columns)

  let body: ReactNode
  if (loading) {
    body = (
      <ul className={gridClass} style={gridStyle}>
        {Array.from({ length: 8 }, (_, i) => (
          <li key={i} className="grid min-w-0 justify-items-center gap-2 px-1 pt-2.5 pb-2">
            <Skeleton className="size-10 rounded-xl" />
            <Skeleton className="h-3 w-12" />
          </li>
        ))}
      </ul>
    )
  } else if (ids.length === 0) {
    body = empty ?? <Empty icon={emptyIcon} title={labels.empty} />
  } else {
    body = capped.sections.map((section, index) => {
      const titleId = `${base}-section-${index}`
      return (
        <section
          key={section.id}
          data-slot="launcher-section"
          aria-labelledby={section.title ? titleId : undefined}
          className="grid min-w-0 gap-1"
        >
          {section.title && (
            <h2
              id={titleId}
              className="min-w-0 truncate px-1 text-xs font-semibold text-muted-foreground"
              dir="auto"
              title={section.title}
            >
              {section.title}
            </h2>
          )}
          <ul className={gridClass} style={gridStyle}>
            {section.apps.map((app) => (
              <LauncherTile
                key={app.id}
                app={app}
                variant={variant}
                active={app.id === activeId}
                actions={tileActions(app, handlers, labels)}
                labels={labels}
                onFocusTile={setFocusedId}
                onOpen={onOpen}
              />
            ))}
          </ul>
        </section>
      )
    })
  }

  return (
    <div
      data-slot="launcher-grid"
      data-variant={variant}
      role="group"
      aria-label={label}
      aria-busy={loading || undefined}
      className={cn("grid min-w-0 gap-4", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveFocus(event)
      }}
      {...props}
    >
      {body}
      {!loading && capped.hidden > 0 && (
        <div data-slot="launcher-grid-more" className="flex min-w-0 flex-wrap items-center gap-2 px-1">
          <span className="min-w-0 text-xs text-muted-foreground tabular-nums">
            {labels.hiddenTiles(capped.hidden)}
          </span>
          {onShowAll && (
            <Button size="sm" variant="ghost" onClick={onShowAll}>
              {labels.showAll}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

export { LauncherGrid }
