import { useRef, useState, type ComponentProps, type KeyboardEvent, type PointerEvent } from "react"
import { clampSize, resizeBy, type PanelEdge } from "../lib/resize"
import { cn } from "../lib/utils"

export interface SplitterProps extends Omit<
  ComponentProps<"div">,
  "onChange" | "children" | "role" | "aria-valuenow" | "aria-label"
> {
  value: number
  onValueChange: (value: number) => void
  min: number
  max: number
  label: string
  edge: PanelEdge
  step?: number
  resetValue?: number
}

function isRtl(element: HTMLElement): boolean {
  return getComputedStyle(element).direction === "rtl"
}

function Splitter({
  value,
  onValueChange,
  min,
  max,
  label,
  edge,
  step = 16,
  resetValue,
  className,
  ...props
}: SplitterProps) {
  const [dragging, setDragging] = useState(false)
  const drag = useRef({ x: 0, start: 0, rtl: false })

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    event.currentTarget.setPointerCapture(event.pointerId)
    drag.current = { x: event.clientX, start: value, rtl: isRtl(event.currentTarget) }
    setDragging(true)
  }

  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    if (!dragging) return
    const { x, start, rtl } = drag.current
    onValueChange(resizeBy(start, event.clientX - x, edge, rtl, min, max))
  }

  const stop = (event: PointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId))
      event.currentTarget.releasePointerCapture(event.pointerId)
    setDragging(false)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const rtl = isRtl(event.currentTarget)
    const moves: Record<string, number> = { ArrowLeft: -step, ArrowRight: step }
    if (event.key in moves) {
      event.preventDefault()
      onValueChange(resizeBy(value, moves[event.key] ?? 0, edge, rtl, min, max))
    } else if (event.key === "Home" || event.key === "End") {
      event.preventDefault()
      onValueChange(event.key === "Home" ? min : max)
    } else if (event.key === "Enter" && resetValue !== undefined) {
      event.preventDefault()
      onValueChange(clampSize(resetValue, min, max))
    }
  }

  return (
    <div
      data-slot="splitter"
      data-dragging={dragging || undefined}
      role="separator"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={clampSize(value, min, max)}
      aria-valuemin={min}
      aria-valuemax={max}
      className={cn(
        "relative z-10 w-px shrink-0 cursor-col-resize bg-border outline-hidden touch-none select-none before:absolute before:inset-y-0 before:-inset-x-1",
        "after:absolute after:inset-y-0 after:start-0 after:w-0.5 after:bg-ring after:opacity-0 focus-visible:after:opacity-100 data-dragging:after:opacity-100",
        className,
      )}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={stop}
      onPointerCancel={stop}
      onKeyDown={onKeyDown}
      onDoubleClick={resetValue === undefined ? undefined : () => onValueChange(clampSize(resetValue, min, max))}
      {...props}
    />
  )
}

export { Splitter }
