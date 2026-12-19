import { ChevronLeft, ChevronRight, ImageOff, X } from "lucide-react"
import { Dialog as DialogPrimitive } from "radix-ui"
import { useEffect, useRef, useState, type ComponentProps, type PointerEvent } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { Skeleton } from "../skeleton"
import { shotRatio, swipeStep, viewerStep, wrapIndex, type Screenshot } from "./store-shots-model"

export interface ScreenshotStripLabels {
  label: string
  shot: (number: number, total: number) => string
  previous: string
  next: string
  close: string
  broken: string
}

export const screenshotStripLabels: ScreenshotStripLabels = {
  label: "Screenshots",
  shot: (number, total) => `Screenshot ${number} of ${total}`,
  previous: "Previous",
  next: "Next",
  close: "Close",
  broken: "This picture did not load",
}

const isRtl = (node: Element) => getComputedStyle(node).direction === "rtl"

function Shot({ shot, broken, className }: { shot: Screenshot; broken: string; className?: string }) {
  const [failed, setFailed] = useState<string>()
  if (failed === shot.src) {
    return (
      <span
        data-slot="screenshot-broken"
        className="grid size-full min-w-40 place-content-center justify-items-center gap-2 bg-muted p-4 text-center text-xs text-muted-foreground [&_svg]:size-6"
      >
        <ImageOff aria-hidden />
        {broken}
      </span>
    )
  }
  return (
    <img
      src={shot.src}
      alt=""
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      draggable={false}
      className={className}
      onError={() => setFailed(shot.src)}
    />
  )
}

export interface ScreenshotStripProps extends Omit<ComponentProps<"div">, "children"> {
  shots: readonly Screenshot[]
  loading?: boolean
  maxShots?: number
  index?: number | null
  defaultIndex?: number | null
  onIndexChange?: (index: number | null) => void
  labels?: Partial<ScreenshotStripLabels>
}

const roundButton =
  "size-11 rounded-full bg-paper text-paper-foreground not-disabled:not-aria-disabled:hover:bg-paper not-disabled:not-aria-disabled:hover:text-paper-foreground [&_svg]:size-5"

function ScreenshotStrip({
  shots: allShots,
  loading = false,
  maxShots = 30,
  index: indexProp,
  defaultIndex = null,
  onIndexChange,
  labels: labelOverrides,
  className,
  ...props
}: ScreenshotStripProps) {
  const labels = { ...screenshotStripLabels, ...labelOverrides }
  const [inner, setInner] = useState<number | null>(defaultIndex)
  const strip = useRef<HTMLUListElement>(null)
  const lastShown = useRef(0)
  const start = useRef<{ id: number; x: number; y: number } | null>(null)
  const shots = allShots.slice(0, Math.max(0, maxShots))
  const wanted = indexProp === undefined ? inner : indexProp
  const open = wanted !== null && shots.length > 0
  const index = wrapIndex(wanted ?? 0, shots.length)
  const shown = shots[index]

  useEffect(() => {
    if (open) lastShown.current = index
  }, [open, index, lastShown])

  const show = (next: number | null) => {
    if (indexProp === undefined) setInner(next)
    onIndexChange?.(next)
  }
  const step = (by: number) => show(wrapIndex(index + by, shots.length))
  const endSwipe = (event: PointerEvent<HTMLDivElement>) => {
    const from = start.current
    start.current = null
    if (!from || from.id !== event.pointerId || shots.length < 2) return
    const by = swipeStep(event.clientX - from.x, event.clientY - from.y, isRtl(event.currentTarget))
    if (by !== 0) step(by)
  }

  if (loading) {
    return (
      <div data-slot="screenshot-strip-skeleton" aria-hidden className={cn("flex min-w-0 gap-3", className)}>
        {[0, 1, 2].map((item) => (
          <Skeleton key={item} className="h-80 w-40 shrink-0 rounded-3xl" />
        ))}
      </div>
    )
  }
  if (shots.length === 0) return null
  return (
    <div data-slot="screenshot-strip" className={cn("min-w-0", className)} {...props}>
      <ul
        ref={strip}
        aria-label={labels.label}
        className="flex min-w-0 snap-x gap-3 overflow-x-auto px-0.5 pt-0.5 pb-2 [scrollbar-width:thin]"
      >
        {shots.map((shot, at) => (
          <li key={shot.id} className="shrink-0 snap-start">
            <button
              type="button"
              data-slot="screenshot"
              aria-haspopup="dialog"
              aria-label={[labels.shot(at + 1, shots.length), shot.alt].filter(Boolean).join(": ")}
              className="squircle block h-80 max-w-[85vw] min-w-20 overflow-hidden rounded-3xl bg-muted outline-hidden focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
              style={{ aspectRatio: shotRatio(shot) }}
              onClick={() => show(at)}
            >
              <Shot shot={shot} broken={labels.broken} className="h-full w-auto max-w-none object-cover" />
            </button>
          </li>
        ))}
      </ul>
      <DialogPrimitive.Root open={open} onOpenChange={(next) => !next && show(null)}>
        <DialogPrimitive.Portal>
          <DialogPrimitive.Overlay
            data-slot="screenshot-viewer-overlay"
            className="fixed inset-0 z-50 animate-fade-in bg-stage/92 data-[state=closed]:animate-fade-out"
          />
          <DialogPrimitive.Content
            data-slot="screenshot-viewer"
            aria-describedby={undefined}
            className="fixed inset-0 z-50 grid animate-fade-in grid-cols-[1fr_auto_1fr] grid-rows-[minmax(0,1fr)] items-center gap-3 p-4 outline-hidden data-[state=closed]:animate-fade-out max-sm:grid-cols-2 max-sm:grid-rows-[minmax(0,1fr)_auto]"
            onKeyDown={(event) => {
              const next = viewerStep(event.key, index, shots.length, isRtl(event.currentTarget))
              if (next === null) return
              event.preventDefault()
              show(next)
            }}
            onCloseAutoFocus={(event) => {
              event.preventDefault()
              strip.current?.querySelectorAll<HTMLElement>('[data-slot="screenshot"]')[lastShown.current]?.focus()
            }}
            onPointerDown={(event) => {
              start.current = { id: event.pointerId, x: event.clientX, y: event.clientY }
            }}
            onPointerUp={endSwipe}
            onPointerCancel={() => {
              start.current = null
            }}
          >
            <DialogPrimitive.Title className="sr-only" aria-live="polite">
              {[labels.shot(index + 1, shots.length), shown?.alt].filter(Boolean).join(": ")}
            </DialogPrimitive.Title>
            <div className="flex justify-end max-sm:order-2">
              {shots.length > 1 && (
                <IconButton label={labels.previous} className={roundButton} onClick={() => step(-1)}>
                  <ChevronLeft aria-hidden className="rtl:-scale-x-100" />
                </IconButton>
              )}
            </div>
            <div className="grid size-full min-h-0 min-w-0 touch-pan-y place-items-center max-sm:order-1 max-sm:col-span-2">
              {shown && (
                <Shot
                  key={shown.id}
                  shot={shown}
                  broken={labels.broken}
                  className="squircle max-h-full max-w-full rounded-3xl object-contain"
                />
              )}
            </div>
            <div className="flex justify-start max-sm:order-3">
              {shots.length > 1 && (
                <IconButton label={labels.next} className={roundButton} onClick={() => step(1)}>
                  <ChevronRight aria-hidden className="rtl:-scale-x-100" />
                </IconButton>
              )}
            </div>
            <DialogPrimitive.Close asChild>
              <IconButton label={labels.close} className={cn(roundButton, "absolute end-4 top-4")}>
                <X aria-hidden />
              </IconButton>
            </DialogPrimitive.Close>
          </DialogPrimitive.Content>
        </DialogPrimitive.Portal>
      </DialogPrimitive.Root>
    </div>
  )
}

export { ScreenshotStrip }
