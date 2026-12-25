import { ChevronLeft } from "lucide-react"
import { motion } from "motion/react"
import { useEffect, useRef, type ComponentProps, type CSSProperties, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { duration, ease, spring } from "../motion/tokens"
import { IconButton } from "./button"

export type PhoneLayoutView = "list" | "detail"
export type PhoneLayoutMode = "auto" | "narrow" | "wide"

export interface PhoneLayoutProps extends Omit<ComponentProps<"div">, "children"> {
  list: ReactNode
  detail: ReactNode
  view: PhoneLayoutView
  onBack: () => void
  mode?: PhoneLayoutMode
  placeholder?: ReactNode
  detailTitle?: ReactNode
  detailHeader?: boolean
  listWidth?: string
  backLabel?: string
  listLabel?: string
  detailLabel?: string
}

export interface PhoneLayoutLabels {
  backLabel: string
}

export const phoneLayoutLabels: PhoneLayoutLabels = {
  backLabel: "Back",
}

const gridByMode = {
  auto: "grid-cols-1 @3xl/phone-layout:grid-cols-[var(--phone-layout-list,17.5rem)_minmax(0,1fr)]",
  narrow: "grid-cols-1",
  wide: "grid-cols-[var(--phone-layout-list,17.5rem)_minmax(0,1fr)]",
} as const

const hiddenByMode = {
  auto: "@max-3xl/phone-layout:hidden",
  narrow: "hidden",
  wide: "",
} as const

const listByMode = {
  auto: "@3xl/phone-layout:border-e @3xl/phone-layout:border-border",
  narrow: "",
  wide: "border-e border-border",
} as const

const pushByMode = {
  auto: "@max-3xl/phone-layout:translate-x-[calc(var(--push)*100%)] @max-3xl/phone-layout:rtl:translate-x-[calc(var(--push)*-100%)]",
  narrow: "translate-x-[calc(var(--push)*100%)] rtl:translate-x-[calc(var(--push)*-100%)]",
  wide: "",
} as const

const headerByMode = {
  auto: "@3xl/phone-layout:hidden",
  narrow: "",
  wide: "hidden",
} as const

const enter = spring.ui
const leave = { duration: duration.fast, ease: ease.exit }

function PhoneLayout({
  list,
  detail,
  view,
  onBack,
  mode = "auto",
  placeholder,
  detailTitle,
  detailHeader = true,
  listWidth,
  backLabel = phoneLayoutLabels.backLabel,
  listLabel,
  detailLabel,
  className,
  style,
  ...props
}: PhoneLayoutProps) {
  const showingDetail = view === "detail"
  const listRef = useRef<HTMLElement>(null)
  const detailRef = useRef<HTMLElement>(null)
  const startRef = useRef<HTMLDivElement>(null)
  const lastView = useRef(view)
  useEffect(() => {
    if (lastView.current === view) return
    lastView.current = view
    const shown = view === "detail" ? detailRef.current : listRef.current
    const hidden = view === "detail" ? listRef.current : detailRef.current
    if (!shown || !hidden || hidden.getClientRects().length > 0) return
    startRef.current?.scrollIntoView({ block: "nearest" })
    const active = shown.ownerDocument.activeElement
    if (active && active !== shown.ownerDocument.body && !hidden.contains(active)) return
    shown.focus({ preventScroll: true })
  }, [view])
  return (
    <div
      data-slot="phone-layout"
      data-view={view}
      data-mode={mode}
      className={cn("@container/phone-layout relative h-full min-h-0 w-full min-w-0 overflow-hidden", className)}
      style={listWidth ? ({ ...style, "--phone-layout-list": listWidth } as CSSProperties) : style}
      {...props}
    >
      <div ref={startRef} data-slot="phone-layout-start" aria-hidden className="absolute inset-x-0 top-0 h-0" />
      <div className={cn("grid h-full min-h-0 min-w-0 grid-rows-1", gridByMode[mode])}>
        <section
          ref={listRef}
          data-slot="phone-layout-list"
          aria-label={listLabel}
          tabIndex={-1}
          className={cn(
            "min-h-0 min-w-0 overflow-auto bg-background outline-hidden [scrollbar-width:thin]",
            listByMode[mode],
            showingDetail && hiddenByMode[mode],
          )}
        >
          {list}
        </section>
        <motion.section
          ref={detailRef}
          data-slot="phone-layout-detail"
          aria-label={detailLabel}
          tabIndex={-1}
          initial={false}
          animate={{ "--push": showingDetail ? 0 : 1 }}
          transition={showingDetail ? enter : leave}
          className={cn(
            "flex min-h-0 min-w-0 flex-col bg-surface outline-hidden",
            pushByMode[mode],
            !showingDetail && hiddenByMode[mode],
          )}
        >
          {detailHeader && (
            <header
              data-slot="phone-layout-header"
              className={cn(
                "flex min-h-9.5 min-w-0 shrink-0 items-center gap-2 border-b border-border px-1.5 py-1.5",
                headerByMode[mode],
              )}
            >
              <IconButton label={backLabel} onClick={onBack}>
                <ChevronLeft aria-hidden className="rtl:-scale-x-100" />
              </IconButton>
              {detailTitle != null && detailTitle !== false && detailTitle !== "" && (
                <h2 className="min-w-0 flex-1 truncate text-xs font-semibold" dir="auto">
                  {detailTitle}
                </h2>
              )}
            </header>
          )}
          <div data-slot="phone-layout-body" className="min-h-0 min-w-0 flex-1 overflow-auto [scrollbar-width:thin]">
            {showingDetail ? detail : (placeholder ?? detail)}
          </div>
        </motion.section>
      </div>
    </div>
  )
}

export { PhoneLayout }
