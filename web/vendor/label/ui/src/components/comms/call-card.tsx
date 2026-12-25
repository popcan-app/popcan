import { ChevronUp } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { AutoHeight } from "../../motion/auto-height"
import { Button, type ButtonProps } from "../button"
import { ContactAvatar } from "./contact-avatar"

export interface CallCardLabels {
  label: string
  showCall: (name: string) => string
}

export const callCardLabels: CallCardLabels = {
  label: "Call",
  showCall: (name) => `Show the call: ${name}`,
}

export interface CallCardProps extends ComponentProps<"section"> {
  /** In the corner of the nearest positioned parent, along its bottom edge on narrow screens. */
  floating?: boolean
  label?: string
}

function CallCard({ floating = false, label = callCardLabels.label, className, children, ...props }: CallCardProps) {
  return (
    <section
      data-slot="call-card"
      data-floating={floating || undefined}
      tabIndex={-1}
      aria-label={label}
      className={cn(
        "w-full min-w-0 overflow-y-auto overscroll-contain rounded-widget border border-border bg-popover text-popover-foreground outline-hidden [scrollbar-width:none]",
        floating
          ? "absolute end-5 bottom-5 z-40 max-h-[calc(100%-2.5rem)] animate-pop-in shadow-overlay [--pop-y:12px] max-md:inset-x-0 max-md:bottom-0 max-md:max-h-[calc(100%-3rem)] max-md:rounded-b-none max-md:border-x-0 max-md:border-b-0 max-md:pb-[env(safe-area-inset-bottom)] md:w-88"
          : "max-w-88 shadow-card",
        className,
      )}
      {...props}
    >
      <AutoHeight contentClassName="grid gap-4 p-4">{children}</AutoHeight>
    </section>
  )
}

export type CallRing = "none" | "calling" | "working" | "left"

export interface CallFaceProps extends Omit<ComponentProps<"span">, "children"> {
  name: string
  seed?: string
  icon?: ReactNode
  ring?: CallRing
  /** The part of the time that is left, from 1 to 0, for the ring `left`. */
  left?: number
}

const round = 2 * Math.PI * 23

function CallFace({ name, seed, icon, ring = "none", left = 1, className, ...props }: CallFaceProps) {
  const share = Number.isFinite(left) ? Math.min(1, Math.max(0, left)) : 0
  return (
    <span
      data-slot="call-face"
      data-ring={ring}
      aria-hidden
      className={cn("relative grid size-12 shrink-0 place-items-center", className)}
      {...props}
    >
      {ring === "calling" && (
        <span className="absolute inset-0 animate-live-pulse rounded-full border-2 border-primary" />
      )}
      {ring === "working" && (
        <span className="absolute inset-0 rounded-full border-2 border-border border-t-foreground motion-safe:animate-spin" />
      )}
      {ring === "left" && (
        <svg viewBox="0 0 48 48" className="absolute inset-0 size-full -rotate-90 fill-none stroke-2">
          <circle cx="24" cy="24" r="23" className="stroke-border" />
          <circle
            cx="24"
            cy="24"
            r="23"
            strokeLinecap="round"
            strokeDasharray={round}
            strokeDashoffset={round * (1 - share)}
            className="stroke-warn motion-safe:transition-[stroke-dashoffset] motion-safe:duration-1000 motion-safe:ease-linear"
          />
        </svg>
      )}
      {icon ? (
        <span className="grid size-10 place-items-center rounded-full bg-muted text-foreground [&_svg]:size-4.5">
          {icon}
        </span>
      ) : (
        <ContactAvatar name={name} seed={seed ?? name} size="lg" className="size-10" />
      )}
    </span>
  )
}

export interface CallHeadProps extends Omit<ComponentProps<"div">, "children"> {
  name: string
  face?: ReactNode
  /** What goes on now. The host says it aloud with a live region of its own where it has to. */
  status?: ReactNode
  detail?: ReactNode
  end?: ReactNode
  /** The small card: the whole head opens the call again. */
  onOpen?: () => void
  openLabel?: string
}

function CallHead({
  name,
  face,
  status,
  detail,
  end,
  onOpen,
  openLabel = callCardLabels.showCall(name),
  className,
  ...props
}: CallHeadProps) {
  return (
    <div data-slot="call-head" className={cn("flex min-w-0 items-center gap-3", className)} {...props}>
      <div className="relative flex min-w-0 flex-1 items-center gap-3">
        {face ?? <CallFace name={name} />}
        <div className="grid min-w-0 flex-1 gap-0.5">
          <p dir="auto" title={name} className="min-w-0 truncate text-md font-medium tracking-tight">
            {name}
          </p>
          {status && <div className="min-w-0 text-sm text-pretty text-muted-foreground">{status}</div>}
          {detail && <div className="min-w-0 truncate text-xs text-muted-foreground tabular-nums">{detail}</div>}
        </div>
        {onOpen && (
          <>
            <ChevronUp aria-hidden className="size-4 shrink-0 text-muted-foreground" />
            <button
              type="button"
              aria-label={openLabel}
              onClick={onOpen}
              className="absolute -inset-1.5 rounded-2xl hover:bg-hover"
            />
          </>
        )}
      </div>
      {end && <div className="-me-1 flex shrink-0 gap-2">{end}</div>}
    </div>
  )
}

const bars = [
  ["h-1.5", "0ms"],
  ["h-3", "220ms"],
  ["h-2", "480ms"],
  ["h-2.5", "120ms"],
] as const

function CallSound({ className, ...props }: Omit<ComponentProps<"span">, "children">) {
  return (
    <span
      data-slot="call-sound"
      aria-hidden
      className={cn("inline-flex h-3 shrink-0 items-center gap-0.5", className)}
      {...props}
    >
      {bars.map(([height, delay]) => (
        <span
          key={delay}
          style={{ animationDelay: delay }}
          className={cn("w-0.5 animate-live-pulse rounded-full bg-ok", height)}
        />
      ))}
    </span>
  )
}

export interface CallToggleProps extends Omit<ComponentProps<"button">, "children"> {
  label: string
  icon: ReactNode
  on: boolean
  /** `danger` is for a recording that runs. */
  tone?: "neutral" | "danger"
}

function CallToggle({ label, icon, on, tone = "neutral", className, ...props }: CallToggleProps) {
  return (
    <button
      type="button"
      data-slot="call-toggle"
      aria-pressed={on}
      className={cn(
        "group grid min-w-0 flex-1 justify-items-center gap-1.5 rounded-xl text-2xs text-muted-foreground disabled:opacity-45 aria-pressed:text-foreground",
        className,
      )}
      {...props}
    >
      <span
        aria-hidden
        className={cn(
          "grid size-11 place-items-center rounded-full bg-hover text-foreground transition-colors group-not-disabled:group-hover:bg-selected [&_svg]:size-4.5",
          on &&
            (tone === "danger"
              ? "bg-danger-soft text-danger group-not-disabled:group-hover:bg-danger-soft"
              : "bg-foreground text-background group-not-disabled:group-hover:bg-foreground"),
        )}
      >
        {icon}
      </span>
      <span className="max-w-full min-w-0 text-center [overflow-wrap:anywhere]">{label}</span>
    </button>
  )
}

function CallActions({ className, ...props }: ComponentProps<"div">) {
  return <div data-slot="call-actions" className={cn("flex min-w-0 flex-wrap gap-2", className)} {...props} />
}

/** `neutral` is the main answer, `danger-ghost` hangs up, the rest are quiet. */
function CallAction({ variant = "ghost", className, ...props }: ButtonProps) {
  return (
    <Button
      variant={variant}
      className={cn(
        "min-h-11 min-w-0 flex-1 rounded-full px-4 text-base",
        variant === "ghost" && "bg-hover",
        variant === "danger-ghost" && "bg-danger-soft",
        className,
      )}
      {...props}
    />
  )
}

export { CallAction, CallActions, CallCard, CallFace, CallHead, CallSound, CallToggle }
