import { Dialog as DialogPrimitive } from "radix-ui"
import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  type ComponentProps,
  type CSSProperties,
  type MouseEvent,
  type ReactNode,
} from "react"
import { scrim } from "../../lib/overlay"
import { clampSize } from "../../lib/resize"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { panelWidth, type PanelSize } from "../app-window"
import { Splitter } from "../splitter"
import {
  ShellMenuContext,
  ShowPageContext,
  SidebarPlaceContext,
  type ShellMenu,
  type SidebarPlace,
} from "./shell-context"
import { MenuButton } from "./shell-top"

export const appShellSidebar = { defaultWidth: 264, min: 220, max: 380 } as const

export interface AppShellLabels {
  sidebarLabel: string
  menuLabel: string
  inspectorLabel: string
  resizeLabel: (pane: string) => string
  skipLabel: string
}

export const appShellLabels: AppShellLabels = {
  sidebarLabel: "Sidebar",
  menuLabel: "Menu",
  inspectorLabel: "Inspector",
  resizeLabel: (pane) => `Resize ${pane.toLowerCase()}`,
  skipLabel: "Skip to content",
}

export interface AppShellProps extends Omit<ComponentProps<"div">, "children">, Partial<AppShellLabels> {
  sidebar: ReactNode
  sidebarWidth?: number
  onSidebarWidthChange?: (width: number) => void
  /** The line on top of a narrow screen. Without it the `PageHeader` carries the menu button, in `header` itself or put there by a page through a portal. */
  bar?: ReactNode
  banner?: ReactNode
  header?: ReactNode
  inspector?: ReactNode
  inspectorSize?: PanelSize
  menuOpen?: boolean
  defaultMenuOpen?: boolean
  onMenuOpenChange?: (open: boolean) => void
  children: ReactNode
}

const inSidebar: SidebarPlace = { drawer: false, close: () => {} }

const drawerLinks = ["source-list-item", "section-open", "shell-home"].map((slot) => `[data-slot="${slot}"]`).join(",")

function widthVar(width: number): CSSProperties {
  return { "--app-shell-panel": panelWidth(width) } as CSSProperties
}

function Inspector({
  label,
  size,
  resizeLabel,
  children,
}: {
  label: string
  size: PanelSize | undefined
  resizeLabel: (pane: string) => string
  children: ReactNode
}) {
  const width = size?.width ?? 300
  return (
    <>
      {size?.onWidthChange ? (
        <Splitter
          edge="end"
          value={width}
          onValueChange={size.onWidthChange}
          min={size.min ?? 180}
          max={size.max ?? 480}
          resetValue={size.defaultWidth}
          label={size.label ?? resizeLabel(label)}
          className="@max-5xl/app-shell:hidden"
        />
      ) : (
        <div aria-hidden className="w-px shrink-0 bg-border @max-5xl/app-shell:hidden" />
      )}
      <section
        data-slot="app-shell-inspector"
        aria-label={label}
        style={widthVar(width)}
        className="flex min-h-0 w-(--app-shell-panel) shrink-0 flex-col overflow-y-auto [scrollbar-width:thin] @max-5xl/app-shell:w-auto @max-5xl/app-shell:overflow-visible @max-5xl/app-shell:border-t @max-5xl/app-shell:border-border"
      >
        {children}
      </section>
    </>
  )
}

function AppShell({
  sidebar,
  sidebarWidth,
  onSidebarWidthChange,
  bar,
  banner,
  header,
  inspector,
  inspectorSize,
  menuOpen,
  defaultMenuOpen = false,
  onMenuOpenChange,
  sidebarLabel = appShellLabels.sidebarLabel,
  menuLabel = appShellLabels.menuLabel,
  inspectorLabel = appShellLabels.inspectorLabel,
  resizeLabel = appShellLabels.resizeLabel,
  skipLabel = appShellLabels.skipLabel,
  className,
  children,
  ...props
}: AppShellProps) {
  const contentId = `${useId()}-content`
  const { defaultWidth, min, max } = appShellSidebar
  const [stored, setWidth] = useControllable(sidebarWidth, defaultWidth, onSidebarWidthChange)
  const width = clampSize(Number.isFinite(stored) ? stored : defaultWidth, min, max)
  const [open, setOpen] = useControllable(menuOpen, defaultMenuOpen, onMenuOpenChange)
  const narrowRef = useRef<HTMLSpanElement>(null)
  const menuRef = useRef<HTMLButtonElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const drawer = useRef<{ shown: boolean; widened: boolean; title: HTMLElement | null }>({
    shown: false,
    widened: false,
    title: null,
  })
  const lastPage = useRef<string | undefined>(undefined)

  useEffect(() => {
    const element = narrowRef.current
    if (!open || !element) return undefined
    const observer = new ResizeObserver(() => {
      if (element.getClientRects().length > 0) return
      drawer.current.widened = true
      setOpen(false)
    })
    observer.observe(element)
    return () => observer.disconnect()
  }, [open, setOpen])

  const inDrawer = useMemo<SidebarPlace>(() => ({ drawer: true, close: () => setOpen(false) }), [setOpen])
  const menu = useMemo<ShellMenu>(
    () => ({ label: menuLabel, open, show: () => setOpen(true), button: menuRef }),
    [menuLabel, open, setOpen],
  )
  const oneLine = bar === undefined && Boolean(header)
  const showPage = useCallback(
    (page: string, title: HTMLElement) => {
      const before = lastPage.current
      lastPage.current = page
      if (before === undefined || before === page) return
      if (drawer.current.shown) {
        drawer.current.title = title
        if (open) setOpen(false)
      } else title.focus({ preventScroll: true })
    },
    [open, setOpen],
  )

  const onDrawerClick = (event: MouseEvent<HTMLElement>) => {
    const link = (event.target as HTMLElement).closest(drawerLinks)
    if (link && !link.hasAttribute("aria-haspopup")) setOpen(false)
  }

  const onDrawerClosed = (event: Event) => {
    event.preventDefault()
    const { title, widened } = drawer.current
    drawer.current = { shown: false, widened: false, title: null }
    const active = document.activeElement
    if (title?.isConnected) title.focus({ preventScroll: true })
    else if (active && active !== document.body) return
    else (widened ? contentRef.current : (menuRef.current ?? contentRef.current))?.focus({ preventScroll: true })
  }

  return (
    <ShowPageContext value={showPage}>
      <div
        data-slot="app-shell"
        className={cn(
          "@container/app-shell relative isolate flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-background text-sm text-foreground",
          className,
        )}
        {...props}
      >
        <a
          data-slot="app-shell-skip"
          href={`#${contentId}`}
          onClick={(event) => {
            event.preventDefault()
            contentRef.current?.focus()
          }}
          className="sr-only z-40 rounded-md bg-surface px-3 py-2 font-medium text-foreground shadow-float focus:not-sr-only focus:absolute focus:start-2 focus:top-2"
        >
          {skipLabel}
        </a>
        <span
          ref={narrowRef}
          aria-hidden
          className="pointer-events-none absolute start-0 top-0 hidden size-px @max-3xl/app-shell:block"
        />
        <div className="flex min-h-0 min-w-0 flex-1 @max-3xl/app-shell:flex-col">
          {!oneLine && (
            <header
              data-slot="app-shell-bar"
              className="hidden min-h-12 min-w-0 shrink-0 items-center gap-1 border-b border-border bg-sidebar px-2.5 py-1 text-sidebar-foreground @max-3xl/app-shell:flex"
            >
              <MenuButton menu={menu} />
              {bar}
            </header>
          )}
          <aside
            data-slot="app-shell-sidebar"
            aria-label={sidebarLabel}
            style={widthVar(width)}
            className="flex min-h-0 w-(--app-shell-panel) shrink-0 flex-col overflow-hidden bg-sidebar text-sidebar-foreground @max-3xl/app-shell:hidden"
          >
            <SidebarPlaceContext value={inSidebar}>{sidebar}</SidebarPlaceContext>
          </aside>
          <Splitter
            edge="start"
            value={width}
            onValueChange={setWidth}
            min={min}
            max={max}
            resetValue={defaultWidth}
            label={resizeLabel(sidebarLabel)}
            className="@max-3xl/app-shell:hidden"
          />
          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            <div data-slot="app-shell-banner" role="status" aria-live="polite" className="min-w-0 shrink-0">
              {banner}
            </div>
            <ShellMenuContext value={oneLine ? menu : null}>
              <main data-slot="app-shell-main" className="flex min-h-0 min-w-0 flex-1 flex-col">
                {header}
                <div
                  className={cn(
                    "flex min-h-0 min-w-0 flex-1",
                    inspector && "@max-5xl/app-shell:flex-col @max-5xl/app-shell:overflow-y-auto",
                  )}
                >
                  <div
                    ref={contentRef}
                    id={contentId}
                    data-slot="app-shell-content"
                    tabIndex={-1}
                    className={cn(
                      "min-h-0 min-w-0 flex-1 overflow-auto outline-hidden [scrollbar-width:thin]",
                      inspector && "@max-5xl/app-shell:flex-none @max-5xl/app-shell:overflow-visible",
                    )}
                  >
                    {children}
                  </div>
                  {inspector && (
                    <Inspector label={inspectorLabel} size={inspectorSize} resizeLabel={resizeLabel}>
                      {inspector}
                    </Inspector>
                  )}
                </div>
              </main>
            </ShellMenuContext>
          </div>
        </div>
        <DialogPrimitive.Root open={open} onOpenChange={setOpen}>
          <DialogPrimitive.Overlay data-slot="app-shell-scrim" className={cn(scrim, "absolute")} />
          <DialogPrimitive.Content
            data-slot="app-shell-drawer"
            aria-describedby={undefined}
            onOpenAutoFocus={() => {
              drawer.current = { shown: true, widened: false, title: null }
            }}
            onCloseAutoFocus={onDrawerClosed}
            onClick={onDrawerClick}
            className="absolute inset-y-0 start-0 z-50 flex w-80 max-w-[88%] min-w-0 flex-col overflow-hidden rounded-e-3xl bg-sidebar text-sidebar-foreground shadow-dialog outline-hidden [--pop-scale:1] [--pop-x:-100%] animate-dialog-in data-[state=closed]:animate-dialog-out rtl:[--pop-x:100%]"
          >
            <DialogPrimitive.Title className="sr-only">{sidebarLabel}</DialogPrimitive.Title>
            <SidebarPlaceContext value={inDrawer}>{sidebar}</SidebarPlaceContext>
          </DialogPrimitive.Content>
        </DialogPrimitive.Root>
      </div>
    </ShowPageContext>
  )
}

export { AppShell }
