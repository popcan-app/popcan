import {
  AppIcon,
  Button,
  cn,
  IconTile,
  RadioGroup,
  RadioGroupItem,
  TextButton,
  type AppIconProps,
  type ButtonProps,
} from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import {
  Bot,
  CalendarDays,
  Check,
  ChevronRight,
  CircleAlert,
  CircleX,
  Clock,
  Coins,
  KeyRound,
  LoaderCircle,
  MessageCircle,
  MessageSquare,
  Server,
  ShieldCheck,
  Sparkles,
  TriangleAlert,
  type LucideIcon,
} from "lucide-react"
import { createElement, useEffect, useId, useRef, useState, type ReactNode } from "react"
import type { InboxItem } from "../../api/api.gen"
import { kindOf, type Outcome, type RequestKind, type Settled } from "./request"

export function Press({ className, ...props }: ButtonProps) {
  return <Button size="lg" className={cn("max-md:min-h-11", className)} {...props} />
}

export function Link({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <TextButton onClick={onClick} className="max-md:inline-flex max-md:min-h-11 max-md:items-center">
      {children}
    </TextButton>
  )
}

const colors = new Set(["blue", "amber", "teal", "pink", "green", "red", "violet", "orange", "gray"])

const colorOf = (c?: string): AppIconProps["color"] => (c && colors.has(c) ? (c as AppIconProps["color"]) : undefined)

const kinds: Record<RequestKind, LucideIcon> = {
  pay: Coins,
  send: MessageSquare,
  facts: ShieldCheck,
  change: Sparkles,
  choose: Bot,
  form: Bot,
  signin: KeyRound,
}

function iconOf(item: InboxItem): LucideIcon {
  if (item.calendar) return CalendarDays
  if (item.kind === "message") return MessageCircle
  if (item.kind === "info" || item.kind === "notification") return item.source === "agent" ? Bot : Server
  return kinds[kindOf(item)]
}

export function Mark({ item, size = "md" }: { item: InboxItem; size?: "md" | "lg" }) {
  if (item.source === "app")
    return <AppIcon name={item.sender} src={item.posts?.iconPath} color={colorOf(item.color)} size={size} />
  const icon = createElement(iconOf(item))
  if (size === "lg")
    return (
      <IconTile
        icon={icon}
        variant="solid"
        tone={item.source === "agent" ? "agent" : "brand"}
        size="lg"
        className="size-10 rounded-xl [&_svg]:size-5"
      />
    )
  return (
    <span aria-hidden className="grid size-7 shrink-0 place-items-center text-muted-foreground [&_svg]:size-4.5">
      {icon}
    </span>
  )
}

export function Words({ by, children, big = false }: { by: string; children: string; big?: boolean }) {
  return (
    <figure className="grid min-w-0 gap-1">
      <figcaption className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
        <bdi>{by}</bdi>
      </figcaption>
      <blockquote
        dir="auto"
        className={cn(
          "min-w-0 border-s-2 border-border ps-3 whitespace-pre-line [overflow-wrap:anywhere]",
          big ? "text-base leading-relaxed" : "text-sm",
        )}
      >
        {children}
      </blockquote>
    </figure>
  )
}

export function Facts({ rows, stacked = false }: { rows: readonly (readonly [string, string])[]; stacked?: boolean }) {
  return (
    <dl
      className={cn(
        "grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-1.5 text-sm",
        stacked && "max-md:grid-cols-1 max-md:gap-y-0.5 max-md:[&_dd]:pb-2",
      )}
    >
      {rows.map(([name, value]) => (
        <div key={name} className="contents">
          <dt dir="auto" className="max-w-40 text-muted-foreground [overflow-wrap:anywhere]">
            {name}
          </dt>
          <dd dir="auto" className="min-w-0 whitespace-pre-line [overflow-wrap:anywhere]">
            {value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

export function Warning({ children }: { children: ReactNode }) {
  return (
    <p className="flex min-w-0 items-start gap-2 text-sm font-medium text-danger">
      <TriangleAlert aria-hidden className="mt-px size-4 shrink-0" />
      <span className="min-w-0 [overflow-wrap:anywhere]">{children}</span>
    </p>
  )
}

export function Fold({ label, start = false, children }: { label: string; start?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(start)
  const id = useId()
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => setOpen(!open)}
        className="flex min-h-8 min-w-0 items-center gap-1.5 rounded-sm text-start text-sm text-muted-foreground hover:text-foreground max-md:min-h-11"
      >
        <ChevronRight
          aria-hidden
          className={cn(
            "size-4 shrink-0 transition-transform motion-reduce:transition-none rtl:-scale-x-100",
            open && "rotate-90 rtl:rotate-90",
          )}
        />
        {label}
      </button>
      <Collapse open={open} id={id}>
        <div className="min-w-0 pt-1 pb-2">{children}</div>
      </Collapse>
    </div>
  )
}

const outcomes: Record<Outcome, readonly [LucideIcon, string]> = {
  answered: [Check, "text-ok"],
  sending: [LoaderCircle, "text-muted-foreground [&_svg]:animate-spin motion-reduce:[&_svg]:animate-none"],
  denied: [CircleX, "text-muted-foreground"],
  expired: [Clock, "text-muted-foreground"],
  elsewhere: [Check, "text-ok"],
  nothing: [CircleAlert, "text-muted-foreground"],
  unsent: [CircleAlert, "text-danger"],
  refused: [CircleAlert, "text-danger"],
  failed: [CircleAlert, "text-danger"],
}

export function OutcomeIcon({ outcome }: { outcome: Outcome }) {
  const [Icon, tone] = outcomes[outcome]
  return (
    <span className={cn("mt-px flex shrink-0 [&_svg]:size-4", tone)}>
      <Icon aria-hidden />
    </span>
  )
}

/** Takes the focus when the button that had it is gone. */
function useFocusLeft<E extends HTMLElement>(focus: boolean) {
  const line = useRef<E>(null)
  useEffect(() => {
    if (focus && document.activeElement === document.body) line.current?.focus({ preventScroll: true })
  }, [focus])
  return line
}

function Said({ focus, children }: { focus: boolean; children: string }) {
  const line = useFocusLeft<HTMLParagraphElement>(focus)
  return (
    <p
      ref={line}
      role="status"
      tabIndex={-1}
      dir="auto"
      className="min-w-0 text-sm whitespace-pre-line outline-hidden [overflow-wrap:anywhere]"
    >
      {children}
    </p>
  )
}

export function OutcomeLine({
  settled,
  big = false,
  focus = false,
}: {
  settled: Pick<Settled, "outcome" | "text" | "detail">
  big?: boolean
  /** Takes the focus when the button that had it is gone */
  focus?: boolean
}) {
  const line = useFocusLeft<HTMLDivElement>(focus)
  return (
    <div
      ref={line}
      role={settled.outcome === "unsent" || settled.outcome === "refused" ? "alert" : "status"}
      tabIndex={-1}
      className="flex min-w-0 items-start gap-2 outline-hidden"
    >
      <OutcomeIcon outcome={settled.outcome} />
      <div className="grid min-w-0 gap-0.5">
        <p dir="auto" className={cn("min-w-0 font-medium [overflow-wrap:anywhere]", big ? "text-base" : "text-sm")}>
          {settled.text}
        </p>
        {settled.detail && (
          <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {settled.detail}
          </p>
        )}
      </div>
    </div>
  )
}

/** A question that ended: what was asked, muted, and the answer, or how it ended without one. */
export function Ended({
  title,
  settled,
  below,
  focus = false,
}: {
  title: string
  settled: Pick<Settled, "outcome" | "text" | "detail" | "said" | "given"> | undefined
  /** What stands there while it waits */
  below?: string
  focus?: boolean
}) {
  const answered = settled?.outcome === "answered" || settled?.outcome === "elsewhere"
  const said = answered ? settled.said : undefined
  const given = answered && !said ? settled.given : undefined
  return (
    <div className="grid min-w-0 gap-1">
      <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
        {title}
      </p>
      {!settled ? (
        <p className="text-sm">{below}</p>
      ) : said ? (
        <Said focus={focus}>{said}</Said>
      ) : given?.length ? (
        <Facts rows={given} stacked />
      ) : (
        <OutcomeLine settled={settled} focus={focus} />
      )}
    </div>
  )
}

export interface Choice {
  value: string
  label: string
  detail?: string
}

const rowClass =
  "min-h-13 px-2 py-2.5 not-first:border-t not-first:border-border data-[state=checked]:bg-hover data-[state=unchecked]:[&_[data-slot=radio-group-indicator]]:inset-ring-control [&>span:first-child>span]:overflow-visible"

const wrapped = (text: ReactNode) => <span className="[overflow-wrap:anywhere] whitespace-normal">{text}</span>

export function Choices({
  label,
  options,
  value,
  busy,
  onValue,
}: {
  label: string
  options: readonly Choice[]
  value: string
  busy: boolean
  onValue: (value: string) => void
}) {
  return (
    <RadioGroup
      variant="row"
      aria-label={label}
      value={value}
      disabled={busy}
      onValueChange={onValue}
      className="min-w-0 border-y border-border"
    >
      {options.map((o) => (
        <RadioGroupItem
          key={o.value}
          value={o.value}
          label={wrapped(o.label)}
          description={o.detail && wrapped(o.detail)}
          className={rowClass}
        />
      ))}
    </RadioGroup>
  )
}
