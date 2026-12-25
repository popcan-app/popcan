import { ArrowRight, Check } from "lucide-react"
import { Children, useEffect, useId, useRef, type ComponentProps, type ReactNode } from "react"
import { focusIsLost } from "../lib/keep-focus"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { Collapse } from "../motion/collapse"
import { Button, type ButtonProps } from "./button"

export type NeedsYouTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

const tones: Record<NeedsYouTone, string> = {
  neutral: "[--ny:var(--color-muted-foreground)]",
  primary: "[--ny:var(--color-primary)]",
  agent: "[--ny:var(--color-agent)]",
  ok: "[--ny:var(--color-ok)]",
  warn: "[--ny:var(--color-warn)]",
  danger: "[--ny:var(--color-danger)]",
}

export interface NeedsYouCardProps extends Omit<ComponentProps<"button">, "title" | "children" | "value"> {
  tone?: NeedsYouTone
  icon: ReactNode
  value?: ReactNode
  title: string
  action?: string
}

function NeedsYouCard({
  tone = "agent",
  icon,
  value,
  title,
  action,
  type = "button",
  className,
  ...props
}: NeedsYouCardProps) {
  return (
    <button
      data-slot="needs-you-card"
      data-tone={tone}
      type={type}
      className={cn(
        "squircle grid min-w-0 grid-rows-[auto_auto_1fr] gap-0.75 rounded-2xl p-3 text-start text-foreground shadow-raise",
        "bg-[color-mix(in_oklab,var(--ny)_11%,var(--color-surface))] not-disabled:hover:bg-[color-mix(in_oklab,var(--ny)_16%,var(--color-surface))] disabled:opacity-45",
        tones[tone],
        className,
      )}
      {...props}
    >
      <span className="flex min-w-0 items-center justify-between gap-2">
        <span
          data-slot="needs-you-card-icon"
          aria-hidden
          className="squircle grid size-6.5 shrink-0 place-items-center rounded-lg bg-(--ny)/18 text-(--ny) [&_svg]:size-3.5"
        >
          {icon}
        </span>
        {value !== undefined && (
          <b
            data-slot="needs-you-card-value"
            dir="auto"
            className="min-w-0 truncate text-[1.375rem] leading-[1.15] font-semibold tracking-tight text-[color-mix(in_oklab,var(--ny)_75%,var(--color-foreground))] tabular-nums"
          >
            {value}
          </b>
        )}
      </span>
      <span data-slot="needs-you-card-title" className="mt-1.5 truncate text-xs font-medium" dir="auto" title={title}>
        {title}
      </span>
      {action && (
        <span
          data-slot="needs-you-card-action"
          className="inline-flex min-w-0 items-center gap-0.5 self-end justify-self-start text-2xs font-semibold text-[color-mix(in_oklab,var(--ny)_80%,var(--color-foreground))] [&_svg]:size-3.5 [&_svg]:shrink-0 rtl:[&_svg]:-scale-x-100"
        >
          <span className="min-w-0 truncate">{action}</span>
          <ArrowRight aria-hidden />
        </span>
      )}
    </button>
  )
}

export interface NeedsYouItemProps extends Omit<ComponentProps<"button">, "title" | "children"> {
  tone?: NeedsYouTone
  icon: ReactNode
  title: string
  from?: ReactNode
  time?: ReactNode
}

function NeedsYouItem({
  tone = "agent",
  icon,
  title,
  from,
  time,
  type = "button",
  className,
  ...props
}: NeedsYouItemProps) {
  return (
    <button
      data-slot="needs-you-item"
      data-tone={tone}
      type={type}
      className={cn(
        "squircle grid min-h-12 w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5 rounded-2xl p-1.5 text-start",
        "not-disabled:hover:bg-surface/60 disabled:opacity-45",
        tones[tone],
        className,
      )}
      {...props}
    >
      <span
        data-slot="needs-you-item-icon"
        aria-hidden
        className="squircle grid size-7.5 place-items-center rounded-lg bg-surface text-(--ny) inset-ring-[0.5px] inset-ring-(--ny)/25 [&_svg]:size-3.5"
      >
        {icon}
      </span>
      <span className="grid min-w-0 leading-tight">
        <span className="truncate text-body font-medium" dir="auto" title={title}>
          {title}
        </span>
        {from && <span className="truncate text-label text-muted-foreground">{from}</span>}
      </span>
      {time ? <span className="self-start pt-1 text-2xs text-muted-foreground tabular-nums">{time}</span> : <span />}
    </button>
  )
}

export interface NeedsYouStripLabels {
  title: (count: number) => string
}

export const needsYouStripLabels: NeedsYouStripLabels = {
  title: (count) => (count <= 0 ? "Nothing needs you" : count === 1 ? "1 thing needs you" : `${count} things need you`),
}

export interface NeedsYouStripProps extends Omit<ComponentProps<"section">, "title"> {
  /** How many still wait. Answered rows may stay in the list without being counted. */
  count: number
  title?: string
  headingAs?: "h2" | "h3" | "h4"
}

function NeedsYouStrip({
  count,
  title = needsYouStripLabels.title(count),
  headingAs: Heading = "h2",
  className,
  children,
  ...props
}: NeedsYouStripProps) {
  const headingId = useId()
  return (
    <section
      data-slot="needs-you-strip"
      data-empty={count <= 0 || undefined}
      aria-labelledby={headingId}
      className={cn("min-w-0", className)}
      {...props}
    >
      <Heading
        id={headingId}
        data-slot="needs-you-strip-title"
        className="flex min-w-0 items-center gap-2 pb-1 text-sm font-medium"
      >
        <span
          aria-hidden
          className={cn("size-1.75 shrink-0 rounded-full", count > 0 ? "bg-agent" : "bg-muted-foreground/45")}
        />
        <span className="min-w-0 [overflow-wrap:anywhere]">{title}</span>
      </Heading>
      {Children.toArray(children).length > 0 && <ul className="min-w-0">{children}</ul>}
    </section>
  )
}

function NeedsYouAction({ className, ...props }: ButtonProps) {
  return (
    <Button
      data-slot="needs-you-action"
      variant="ghost"
      className={cn("bg-selected not-disabled:not-aria-disabled:hover:bg-selected", className)}
      {...props}
    />
  )
}

export interface NeedsYouRowLabels {
  answerLabel: string
}

export const needsYouRowLabels: NeedsYouRowLabels = {
  answerLabel: "Answer",
}

export interface NeedsYouRowProps extends Omit<ComponentProps<"li">, "title" | "children"> {
  title: string
  detail?: string
  /** What the owner must read before the actions: a warning, a limit, the words to be sent. Always in full. */
  note?: ReactNode
  time?: ReactNode
  media?: ReactNode
  /** Makes the title a button that opens the whole request. */
  onOpen?: () => void
  actions?: ReactNode
  /** The question itself, opened under the row by a button at its end. */
  answer?: ReactNode
  answerLabel?: string
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  /** What was answered. The row keeps its height, so nothing moves under the pointer. */
  done?: ReactNode
}

function NeedsYouRow({
  title,
  detail,
  note,
  time,
  media,
  onOpen,
  actions,
  answer,
  answerLabel = needsYouRowLabels.answerLabel,
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  done,
  className,
  onClickCapture,
  ...props
}: NeedsYouRowProps) {
  const base = useId()
  const [open, setOpen] = useControllable(openProp, defaultOpen, onOpenChange)
  const row = useRef<HTMLLIElement>(null)
  const outcome = useRef<HTMLParagraphElement>(null)
  const pressed = useRef(false)
  const isDone = done !== undefined && done !== null && done !== false && done !== ""
  const wasDone = useRef(isDone)
  const held = isDone ? { inert: true, "aria-hidden": true } : {}

  useEffect(() => {
    if (wasDone.current === isDone) return
    wasDone.current = isDone
    const el = row.current
    if (!isDone || !el) return
    const doc = el.ownerDocument
    if (el.contains(doc.activeElement) || (pressed.current && focusIsLost(doc)))
      outcome.current?.focus({ preventScroll: true })
    pressed.current = false
  }, [isDone])

  return (
    <li
      ref={row}
      data-slot="needs-you-row"
      data-done={isDone || undefined}
      className={cn("min-w-0 border-b border-border py-2 last:border-b-0", className)}
      onClickCapture={(event) => {
        pressed.current = true
        onClickCapture?.(event)
      }}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5">
        <div className="flex min-w-0 flex-1 basis-56 items-center gap-3">
          {media && (
            <span aria-hidden data-slot="needs-you-row-media" className="flex shrink-0">
              {media}
            </span>
          )}
          <div className="relative grid min-w-0 flex-1 leading-tight">
            <p
              id={`${base}-title`}
              data-slot="needs-you-row-title"
              dir="auto"
              className={cn("min-w-0 text-sm font-medium [overflow-wrap:anywhere]", isDone && "text-muted-foreground")}
            >
              {onOpen ? (
                <button
                  type="button"
                  onClick={onOpen}
                  className="relative rounded-xs text-start underline-offset-4 before:absolute before:inset-x-0 before:-inset-y-1 hover:underline max-md:before:-inset-y-3.5"
                >
                  {title}
                </button>
              ) : (
                title
              )}
            </p>
            {!isDone && (
              <p
                data-slot="needs-you-row-detail"
                className="flex min-h-4.25 min-w-0 gap-1 text-xs text-muted-foreground"
              >
                {detail && (
                  <span className="min-w-0 truncate" dir="auto" title={detail}>
                    {detail}
                  </span>
                )}
                {detail && time && <span aria-hidden>·</span>}
                {time && <span className="shrink-0 tabular-nums">{time}</span>}
              </p>
            )}
            <p
              ref={outcome}
              role="status"
              tabIndex={-1}
              data-slot="needs-you-row-done"
              className="flex min-h-4.25 min-w-0 items-center gap-1 text-xs text-foreground outline-hidden empty:sr-only"
            >
              {isDone && (
                <>
                  <Check aria-hidden className="size-3.5 shrink-0 text-ok" />
                  <span className="min-w-0 truncate" dir="auto" title={typeof done === "string" ? done : undefined}>
                    {done}
                  </span>
                </>
              )}
            </p>
            {note && (
              <div
                id={`${base}-note`}
                data-slot="needs-you-row-note"
                dir="auto"
                className={cn("min-w-0 pt-1 text-xs [overflow-wrap:anywhere]", isDone && "invisible")}
                {...held}
              >
                {note}
              </div>
            )}
          </div>
        </div>
        {(actions || answer) && (
          <div
            role="group"
            data-slot="needs-you-row-actions"
            aria-labelledby={`${base}-title`}
            aria-describedby={note ? `${base}-note` : undefined}
            className={cn("ms-auto flex max-w-full min-w-0 flex-wrap items-center gap-1.5", isDone && "invisible")}
            {...held}
          >
            {actions}
            {answer && (
              <NeedsYouAction
                aria-expanded={open}
                aria-controls={open ? `${base}-answer` : undefined}
                onClick={() => setOpen(!open)}
              >
                {answerLabel}
              </NeedsYouAction>
            )}
          </div>
        )}
      </div>
      {answer && (
        <Collapse open={open}>
          <div
            id={`${base}-answer`}
            role="group"
            data-slot="needs-you-row-answer"
            aria-labelledby={`${base}-title`}
            className={cn("min-w-0 px-1 pt-2 pb-1", isDone && "invisible")}
            {...held}
          >
            {answer}
          </div>
        </Collapse>
      )}
    </li>
  )
}

export { NeedsYouAction, NeedsYouCard, NeedsYouItem, NeedsYouRow, NeedsYouStrip }
