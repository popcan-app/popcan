import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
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
  children: ReactNode
}

export interface AppWindowLabels {
  sidebarLabel: string
  inspectorLabel: string
  resizeLabel: (pane: string) => string
}

export const appWindowLabels: AppWindowLabels = {
  sidebarLabel: "Sidebar",
  inspectorLabel: "Inspector",
  resizeLabel: (pane) => `Resize ${pane.toLowerCase()}`,
}

function Panel({
  edge,
  size,
  label,
  resizeLabel,
  className,
  children,
}: {
  edge: "start" | "end"
  size: PanelSize | undefined
  label: string
  resizeLabel: (pane: string) => string
  className: string
  children: ReactNode
}) {
  const width = size?.width ?? (edge === "start" ? 276 : 300)
  const aside = (
    <aside
      data-slot={edge === "start" ? "app-window-sidebar" : "app-window-inspector"}
      aria-label={label}
      style={{ width }}
      className={cn("flex min-h-0 shrink-0 flex-col overflow-hidden", className)}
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
    />
  ) : (
    <div aria-hidden className="w-px shrink-0 bg-border" />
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
  className,
  children,
  ...props
}: AppWindowProps) {
  return (
    <div
      data-slot="app-window"
      className={cn(
        "flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-background text-sm text-foreground",
        className,
      )}
      {...props}
    >
      <div className="flex min-h-0 flex-1">
        {sidebar && (
          <Panel
            edge="start"
            size={sidebarSize}
            label={sidebarLabel}
            resizeLabel={resizeLabel}
            className="bg-sidebar text-sidebar-foreground"
          >
            {sidebar}
          </Panel>
        )}
        <div data-slot="app-window-main" className="flex min-h-0 min-w-0 flex-1 flex-col bg-surface">
          {toolbar}
          <div className="flex min-h-0 min-w-0 flex-1">
            <main className="min-h-0 min-w-0 flex-1 overflow-auto [scrollbar-width:thin]">{children}</main>
            {inspector && (
              <Panel
                edge="end"
                size={inspectorSize}
                label={inspectorLabel}
                resizeLabel={resizeLabel}
                className="overflow-y-auto bg-background [scrollbar-width:thin]"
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
