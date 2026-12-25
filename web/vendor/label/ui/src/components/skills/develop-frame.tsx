import { useEffect, useRef, type ComponentProps, type CSSProperties, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { CountBadge } from "../count-badge"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { Splitter } from "../splitter"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../tabs"

export const developParts = ["editor", "panel", "side"] as const

export type DevelopPart = (typeof developParts)[number]

export type DevelopFrameMode = "auto" | "narrow" | "wide"

export interface DevelopPaneSize {
  value: number
  onValueChange?: (value: number) => void
  min?: number
  max?: number
  resetValue?: number
}

export interface DevelopFrameLabels {
  part: string
  parts: Record<DevelopPart, string>
  resizePanel: string
  resizeSide: string
}

export const developFrameLabels: DevelopFrameLabels = {
  part: "Shown part",
  parts: { editor: "Editor", panel: "Runs", side: "Phone and changes" },
  resizePanel: "Resize runs and output",
  resizeSide: "Resize phone and changes",
}

export interface DevelopFrameProps extends Omit<ComponentProps<"div">, "children"> {
  editor: ReactNode
  panel: ReactNode
  side: ReactNode
  panelOpen?: boolean
  onPanelOpenChange?: (open: boolean) => void
  panelSize?: DevelopPaneSize
  sideSize?: DevelopPaneSize
  part?: DevelopPart
  defaultPart?: DevelopPart
  onPartChange?: (part: DevelopPart) => void
  mode?: DevelopFrameMode
  labels?: Partial<DevelopFrameLabels>
}

const styles = {
  auto: {
    root: "max-lg:flex-col",
    bar: "lg:hidden",
    away: "max-lg:hidden",
    splitter: "max-lg:hidden",
    panelOpen:
      "max-lg:flex-1 lg:h-(--develop-panel) lg:max-h-[70%] lg:shrink-0 lg:[&>[data-slot=bottom-panel]]:border-t-0",
    side: "max-lg:flex-1 lg:w-(--develop-side) lg:max-w-[50%] lg:shrink-0",
  },
  narrow: {
    root: "flex-col",
    bar: "",
    away: "hidden",
    splitter: "hidden",
    panelOpen: "flex-1",
    side: "flex-1",
  },
  wide: {
    root: "",
    bar: "hidden",
    away: "",
    splitter: "",
    panelOpen: "h-(--develop-panel) max-h-[70%] shrink-0 [&>[data-slot=bottom-panel]]:border-t-0",
    side: "w-(--develop-side) max-w-[50%] shrink-0",
  },
} as const

const rem = (size: number) => `${Math.max(0, size) / 16}rem`

const defaultPanelSize: DevelopPaneSize = { value: 208 }
const defaultSideSize: DevelopPaneSize = { value: 304 }

function DevelopFrame({
  editor,
  panel,
  side,
  panelOpen = true,
  onPanelOpenChange,
  panelSize = defaultPanelSize,
  sideSize = defaultSideSize,
  part: controlledPart,
  defaultPart = "editor",
  onPartChange,
  mode = "auto",
  labels: labelOverrides,
  className,
  style,
  ...props
}: DevelopFrameProps) {
  const labels = { ...developFrameLabels, ...labelOverrides }
  const [chosen, setChosen] = useControllable(controlledPart, defaultPart, onPartChange)
  const part = chosen === "panel" && !panelOpen ? "editor" : chosen
  const look = styles[mode]
  const refs = {
    editor: useRef<HTMLElement>(null),
    panel: useRef<HTMLDivElement>(null),
    side: useRef<HTMLElement>(null),
  }
  const { editor: editorRef, panel: panelRef, side: sideRef } = refs
  const lastPart = useRef(part)

  useEffect(() => {
    const before = lastPart.current
    if (before === part) return
    lastPart.current = part
    const parts = { editor: editorRef.current, panel: panelRef.current, side: sideRef.current }
    const left = parts[before]
    const active = left?.ownerDocument.activeElement
    if (!left || !active || left.getClientRects().length > 0) return
    if (active === left.ownerDocument.body || left.contains(active)) parts[part]?.focus({ preventScroll: true })
  }, [part, editorRef, panelRef, sideRef])

  const show = (next: DevelopPart) => {
    if (next === "panel" && !panelOpen) onPanelOpenChange?.(true)
    setChosen(next)
  }

  return (
    <div
      data-slot="develop-frame"
      data-part={part}
      data-mode={mode}
      className={cn("flex h-full min-h-0 w-full min-w-0 overflow-hidden bg-background", look.root, className)}
      style={
        { ...style, "--develop-panel": rem(panelSize.value), "--develop-side": rem(sideSize.value) } as CSSProperties
      }
      {...props}
    >
      <div
        data-slot="develop-frame-parts"
        className={cn("flex min-w-0 shrink-0 border-b border-border px-2 py-1.5", look.bar)}
      >
        <SegmentedControl
          aria-label={labels.part}
          value={part}
          onValueChange={(next) => {
            const found = developParts.find((id) => id === next)
            if (found) show(found)
          }}
          className="w-full"
        >
          {developParts.map((id) => (
            <SegmentedControlItem key={id} value={id} title={labels.parts[id]} className="min-h-7 flex-auto">
              {labels.parts[id]}
            </SegmentedControlItem>
          ))}
        </SegmentedControl>
      </div>
      <div
        data-slot="develop-frame-main"
        className={cn("flex min-h-0 min-w-0 flex-1 flex-col", part === "side" && look.away)}
      >
        <section
          ref={editorRef}
          tabIndex={-1}
          data-slot="develop-frame-editor"
          aria-label={labels.parts.editor}
          className={cn("flex min-h-0 min-w-0 flex-1 flex-col outline-hidden", part !== "editor" && look.away)}
        >
          {editor}
        </section>
        {panelOpen && panelSize.onValueChange && (
          <Splitter
            orientation="horizontal"
            edge="end"
            value={panelSize.value}
            onValueChange={panelSize.onValueChange}
            min={panelSize.min ?? 120}
            max={panelSize.max ?? 560}
            resetValue={panelSize.resetValue}
            label={labels.resizePanel}
            className={look.splitter}
          />
        )}
        <div
          ref={panelRef}
          tabIndex={-1}
          data-slot="develop-frame-panel"
          className={cn(
            "flex min-h-0 min-w-0 flex-col outline-hidden [&>*]:min-h-0 [&>*]:flex-1",
            panelOpen && look.panelOpen,
            part !== "panel" && look.away,
          )}
        >
          {panel}
        </div>
      </div>
      {sideSize.onValueChange ? (
        <Splitter
          edge="end"
          value={sideSize.value}
          onValueChange={sideSize.onValueChange}
          min={sideSize.min ?? 240}
          max={sideSize.max ?? 560}
          resetValue={sideSize.resetValue}
          label={labels.resizeSide}
          className={look.splitter}
        />
      ) : (
        <div aria-hidden className={cn("w-px shrink-0 bg-border", look.splitter)} />
      )}
      <section
        ref={sideRef}
        tabIndex={-1}
        data-slot="develop-frame-side"
        aria-label={labels.parts.side}
        className={cn(
          "flex min-h-0 min-w-0 flex-col outline-hidden [&>*]:min-h-0 [&>*]:flex-1",
          look.side,
          part !== "side" && look.away,
        )}
      >
        {side}
      </section>
    </div>
  )
}

export interface DevelopSideTab {
  id: string
  label: string
  count?: number
  countLabel?: string
  content: ReactNode
}

export interface DevelopSideProps extends Omit<ComponentProps<typeof Tabs>, "children" | "orientation"> {
  label: string
  tabs: readonly DevelopSideTab[]
}

function DevelopSide({ label, tabs, defaultValue, className, ...props }: DevelopSideProps) {
  return (
    <Tabs defaultValue={defaultValue ?? tabs[0]?.id} className={cn("min-h-0 gap-0", className)} {...props}>
      <div className="flex min-h-9.5 min-w-0 shrink-0 items-center border-b border-border px-3 py-1.5">
        <TabsList aria-label={label}>
          {tabs.map((tab) => (
            <TabsTrigger key={tab.id} value={tab.id}>
              <span className="truncate">{tab.label}</span>
              {tab.count !== undefined && tab.count > 0 && (
                <CountBadge count={tab.count} label={tab.countLabel ?? String(tab.count)} tone="neutral" />
              )}
            </TabsTrigger>
          ))}
        </TabsList>
      </div>
      {tabs.map((tab) => (
        <TabsContent
          key={tab.id}
          value={tab.id}
          data-slot="develop-side-body"
          className="min-h-0 flex-1 overflow-y-auto outline-hidden [scrollbar-width:thin] focus-visible:inset-ring-2 focus-visible:inset-ring-ring"
        >
          {tab.content}
        </TabsContent>
      ))}
    </Tabs>
  )
}

export { DevelopFrame, DevelopSide }
