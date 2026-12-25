import { PanelLeft, PanelRight } from "lucide-react"
import { useId, useState, type ComponentProps, type CSSProperties, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { Button } from "./button"
import { Splitter } from "./splitter"

export interface PanelSize {
  width: number
  onWidthChange?: (width: number) => void
  min?: number
  max?: number
  defaultWidth?: number
  label?: string
}

export interface AppWindowProps extends Omit<ComponentProps<"div">, "children"> {
  sidebar?: ReactNode
  sidebarLabel?: string
  sidebarSize?: PanelSize
  toolbar?: ReactNode
  inspector?: ReactNode
  inspectorLabel?: string
  inspectorSize?: PanelSize
  statusBar?: ReactNode
  resizeLabel?: (pane: string) => string
  skipLabel?: string
  children: ReactNode
}

export interface AppWindowLabels {
  sidebarLabel: string
  inspectorLabel: string
  resizeLabel: (pane: string) => string
  skipLabel: string
}

export const appWindowLabels: AppWindowLabels = {
  sidebarLabel: "Sidebar",
  inspectorLabel: "Inspector",
  resizeLabel: (pane) => `Resize ${pane.toLowerCase()}`,
  skipLabel: "Skip to content",
}

const narrow = {
  row: "@max-2xl/app-window:flex-col @max-2xl/app-window:overflow-y-auto",
  fixed: "@max-2xl/app-window:flex-none",
  panel:
    "w-(--app-window-panel) @max-2xl/app-window:hidden @max-2xl/app-window:w-auto @max-2xl/app-window:data-open:flex",
  hidden: "@max-2xl/app-window:hidden",
  bar: "hidden @max-2xl/app-window:flex",
} as const

export function panelWidth(width: number): string {
  return `${Math.max(0, width) / 16}rem`
}

function Panel({
  id,
  edge,
  size,
  label,
  open,
  resizeLabel,
  className,
  children,
}: {
  id: string
  edge: "start" | "end"
  size: PanelSize | undefined
  label: string
  open: boolean
  resizeLabel: (pane: string) => string
  className: string
  children: ReactNode
}) {
  const width = size?.width ?? (edge === "start" ? 276 : 300)
  const aside = (
    <aside
      id={id}
      data-slot={edge === "start" ? "app-window-sidebar" : "app-window-inspector"}
      data-open={open || undefined}
      aria-label={label}
      style={{ "--app-window-panel": panelWidth(width) } as CSSProperties}
      className={cn("flex min-h-0 shrink-0 flex-col overflow-hidden", narrow.panel, className)}
    >
      {children}
    </aside>
  )
  const splitter = size?.onWidthChange ? (
    <Splitter
      edge={edge}
      value={width}
      onValueChange={size.onWidthChange}
      min={size.min ?? 180}
      max={size.max ?? 480}
      resetValue={size.defaultWidth}
      label={size.label ?? resizeLabel(label)}
      className={narrow.hidden}
    />
  ) : (
    <div aria-hidden className={cn("w-px shrink-0 bg-border", narrow.hidden)} />
  )
  return edge === "start" ? (
    <>
      {aside}
      {splitter}
    </>
  ) : (
    <>
      {splitter}
      {aside}
    </>
  )
}

function PanelToggle({
  controls,
  open,
  onOpenChange,
  icon,
  children,
}: {
  controls: string
  open: boolean
  onOpenChange: (open: boolean) => void
  icon: ReactNode
  children: string
}) {
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-expanded={open}
      aria-controls={controls}
      onClick={() => onOpenChange(!open)}
      className="aria-expanded:bg-selected"
    >
      {icon}
      {children}
    </Button>
  )
}

const sidebarIcon = <PanelLeft aria-hidden className="rtl:-scale-x-100" />
const inspectorIcon = <PanelRight aria-hidden className="rtl:-scale-x-100" />

function AppWindow({
  sidebar,
  sidebarLabel = appWindowLabels.sidebarLabel,
  sidebarSize,
  toolbar,
  inspector,
  inspectorLabel = appWindowLabels.inspectorLabel,
  inspectorSize,
  statusBar,
  resizeLabel = appWindowLabels.resizeLabel,
  skipLabel = appWindowLabels.skipLabel,
  className,
  children,
  ...props
}: AppWindowProps) {
  const base = useId()
  const mainId = `${base}-main`
  const sidebarId = `${base}-sidebar`
  const inspectorId = `${base}-inspector`
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [inspectorOpen, setInspectorOpen] = useState(false)
  return (
    <div
      data-slot="app-window"
      className={cn(
        "@container/app-window relative flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-background text-sm text-foreground",
        className,
      )}
      {...props}
    >
      <a
        data-slot="app-window-skip"
        href={`#${mainId}`}
        onClick={(event) => {
          const main = document.getElementById(mainId)
          if (!main) return
          event.preventDefault()
          main.focus()
        }}
        className="sr-only z-50 rounded-md bg-surface px-3 py-2 font-medium text-foreground shadow-float focus:not-sr-only focus:absolute focus:start-2 focus:top-2"
      >
        {skipLabel}
      </a>
      {(sidebar || inspector) && (
        <div
          data-slot="app-window-panels"
          className={cn(
            "min-w-0 shrink-0 flex-wrap items-center gap-1.5 border-b border-border bg-sidebar px-2 py-1.5",
            narrow.bar,
          )}
        >
          {sidebar && (
            <PanelToggle controls={sidebarId} open={sidebarOpen} onOpenChange={setSidebarOpen} icon={sidebarIcon}>
              {sidebarLabel}
            </PanelToggle>
          )}
          {inspector && (
            <PanelToggle
              controls={inspectorId}
              open={inspectorOpen}
              onOpenChange={setInspectorOpen}
              icon={inspectorIcon}
            >
              {inspectorLabel}
            </PanelToggle>
          )}
        </div>
      )}
      <div className={cn("flex min-h-0 flex-1", narrow.row)}>
        {sidebar && (
          <Panel
            id={sidebarId}
            edge="start"
            size={sidebarSize}
            label={sidebarLabel}
            open={sidebarOpen}
            resizeLabel={resizeLabel}
            className="bg-sidebar text-sidebar-foreground"
          >
            {sidebar}
          </Panel>
        )}
        <div
          data-slot="app-window-main"
          className={cn("flex min-h-0 min-w-0 flex-1 flex-col bg-surface", narrow.fixed)}
        >
          {toolbar}
          <div className={cn("flex min-h-0 min-w-0 flex-1 @max-2xl/app-window:flex-col", narrow.fixed)}>
            <main
              id={mainId}
              tabIndex={-1}
              className={cn(
                "min-h-0 min-w-0 flex-1 overflow-auto outline-hidden [scrollbar-width:thin]",
                narrow.fixed,
                "@max-2xl/app-window:overflow-visible",
              )}
            >
              {children}
            </main>
            {inspector && (
              <Panel
                id={inspectorId}
                edge="end"
                size={inspectorSize}
                label={inspectorLabel}
                open={inspectorOpen}
                resizeLabel={resizeLabel}
                className="overflow-y-auto bg-background [scrollbar-width:thin] @max-2xl/app-window:border-t @max-2xl/app-window:border-border"
              >
                {inspector}
              </Panel>
            )}
          </div>
        </div>
      </div>
      {statusBar}
    </div>
  )
}

export { AppWindow }
