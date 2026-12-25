import { Button, cn, CopyButton, SettingsRow, StatusLabel, type ButtonProps, type Status } from "@popcan/ui"
import { ChevronRight, LoaderCircle } from "lucide-react"
import { useId, useMemo, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copyText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useHead } from "../settings/head"
import { servicesPath } from "./model"

export const rows = "grid min-w-0 divide-y divide-border border-y border-border"

export const touch =
  "max-md:[&_button:not([role=switch],[role=checkbox],[role=radio],[data-slot=text-button])]:min-h-11 max-md:[&_button:not([role=switch],[role=checkbox],[role=radio],[data-slot=text-button])]:min-w-11 max-md:[&_[data-slot=text-button]]:min-h-11 max-md:[&_[data-slot=input]]:min-h-11"

/** A heading under the title of the page, which the narrow layout keeps in its header. */
export function H({ sub = 0, ...props }: { sub?: number } & ComponentProps<"h3">) {
  const Tag = `h${(useNarrow() ? 2 : 3) + sub}` as "h3"
  return <Tag {...props} />
}

export function Act({ className, variant = "ghost", ...props }: ButtonProps) {
  const calm = variant === "danger-ghost"
  return (
    <Button
      variant={calm ? "quiet" : variant}
      className={cn(
        variant === "ghost" && "bg-hover",
        calm
          ? "px-0 not-disabled:not-aria-disabled:hover:bg-transparent not-disabled:not-aria-disabled:hover:text-danger"
          : "max-md:px-4",
        className,
      )}
      {...props}
    />
  )
}

/** A page inside Services. A long title is the name on a wide window; a narrow one shows the short name above it. */
export function Page({
  title,
  short,
  lead,
  end,
  parent,
  children,
}: {
  title?: string
  short?: string
  lead?: string
  end?: ReactNode
  parent?: { label: string; path: string }
  children: ReactNode
}) {
  const narrow = useNarrow()
  const long = narrow && short !== undefined
  const name = long ? short : title
  const label = parent?.label ?? t("services.back")
  const path = parent?.path ?? servicesPath
  const inside = title !== undefined
  useHead(
    useMemo(
      () => ({
        title: name,
        description: long ? undefined : lead,
        aside: end && <div className={cn("flex shrink-0 items-center gap-2", touch)}>{end}</div>,
        parent: inside ? { label, onBack: () => navigate(path) } : undefined,
      }),
      [name, long, lead, end, inside, label, path],
    ),
  )
  return (
    <div className={cn("grid min-w-0 content-start gap-10 max-md:gap-8", touch)}>
      {long && (
        <div className="grid min-w-0 gap-2">
          <h2 className="text-2xl font-medium tracking-tight text-balance [overflow-wrap:anywhere]">{title}</h2>
          {lead && <p className="text-base text-muted-foreground">{lead}</p>}
        </div>
      )}
      {children}
    </div>
  )
}

export function Section({
  title,
  hint,
  action,
  children,
}: {
  title: string
  hint?: string
  action?: ReactNode
  children: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-3">
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        <div className="grid min-w-0 flex-[1_1_10rem] gap-1">
          <H id={id} className="text-title font-medium">
            {title}
          </H>
          {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}

export function Rows({ children }: { children: ReactNode }) {
  return <div className={rows}>{children}</div>
}

export function Row({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children?: ReactNode }) {
  return (
    <SettingsRow label={label} description={hint}>
      {children}
    </SettingsRow>
  )
}

export function State({ status, children }: { status: Status | "warn"; children: ReactNode }) {
  if (status === "busy")
    return (
      <span className="inline-flex max-w-full min-w-0 items-center gap-1.5 text-muted-foreground">
        <LoaderCircle aria-hidden className="size-3.5 shrink-0 motion-safe:animate-spin" />
        {children}
      </span>
    )
  return (
    <StatusLabel
      status={status === "warn" ? "busy" : status}
      className={cn(
        "text-muted-foreground",
        status === "warn" && "[&_[data-slot=status-dot]]:size-1.75 [&_[data-slot=status-dot]]:animate-none",
      )}
    >
      {children}
    </StatusLabel>
  )
}

export function OpenRow({
  label,
  line,
  end,
  onClick,
}: {
  label: string
  line?: string
  end?: ReactNode
  onClick: () => void
}) {
  return (
    <li className="min-w-0">
      <button
        type="button"
        onClick={onClick}
        className="group flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <span className="flex min-w-0 flex-1 items-center gap-x-5 gap-y-1 max-md:flex-col max-md:items-start">
          <span className="grid min-w-0 flex-1 gap-px">
            <span className="text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
              {label}
            </span>
            {line && (
              <span className="text-xs [overflow-wrap:anywhere] text-muted-foreground" dir="auto">
                {line}
              </span>
            )}
          </span>
          {end && <span className="shrink-0 text-sm text-muted-foreground max-md:shrink">{end}</span>}
        </span>
        <ChevronRight
          aria-hidden
          className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none rtl:-scale-x-100"
        />
      </button>
    </li>
  )
}

export function Attention({
  icon,
  tone = "warn",
  title,
  children,
  actions,
}: {
  icon: ReactNode
  tone?: "warn" | "danger" | "quiet"
  title: string
  children: ReactNode
  actions?: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-4 rounded-3xl bg-surface-2 p-6 max-md:p-4">
      <div className="grid min-w-0 gap-2">
        <H id={id} className="flex items-start gap-2.5 text-title font-medium [overflow-wrap:anywhere]">
          <span
            aria-hidden
            className={cn(
              "mt-0.5 shrink-0 [&_svg]:size-4.5",
              { warn: "text-warn", danger: "text-danger", quiet: "text-muted-foreground" }[tone],
            )}
          >
            {icon}
          </span>
          {title}
        </H>
        <div className="grid max-w-[70ch] min-w-0 gap-3 text-sm leading-relaxed text-pretty [overflow-wrap:anywhere]">
          {children}
        </div>
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2 max-md:grid">{actions}</div>}
    </section>
  )
}

export function useCopy(onCopied?: () => void) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle")
  const copy = (text: string, source?: HTMLElement | null) => {
    copyText(text)
      .then(() => {
        setState("copied")
        onCopied?.()
      })
      .catch(() => {
        setState("failed")
        if (source) getSelection()?.selectAllChildren(source)
      })
  }
  return { state, copy }
}

/** A value to copy as a whole. When the browser refuses, the text is selected, so it can still be taken by hand. */
export function Copy({
  what,
  label,
  value,
  onCopied,
}: {
  what: "key" | "address"
  label: string
  value: string
  onCopied?: () => void
}) {
  const { state, copy } = useCopy(onCopied)
  const text = useRef<HTMLSpanElement>(null)
  return (
    <div className="grid min-w-0 gap-1.5">
      <div
        role="group"
        aria-label={label}
        className="flex min-h-9 min-w-0 items-center gap-1 rounded-md bg-surface-2 ps-2.5 pe-1 inset-ring inset-ring-input max-md:min-h-11"
      >
        <span
          ref={text}
          dir="ltr"
          className="min-w-0 flex-1 py-2 font-mono text-xs leading-relaxed [overflow-wrap:anywhere] select-all"
        >
          {value}
        </span>
        <CopyButton
          {...kitProps.copyButton}
          copied={state === "copied"}
          copyLabel={t("services.copy.what", { what })}
          onClick={() => copy(value, text.current)}
        />
      </div>
      <p role="alert" className="text-sm text-warn empty:hidden">
        {state === "failed" ? t("services.copy.failed") : ""}
      </p>
    </div>
  )
}

export function Facts({ items }: { items: readonly (readonly [string, ReactNode] | false | undefined)[] }) {
  return (
    <dl className="grid min-w-0">
      {items.flatMap((item) =>
        item
          ? [
              <div
                key={item[0]}
                className="grid min-w-0 grid-cols-[8rem_minmax(0,1fr)] gap-x-4 border-t border-border py-2.5 text-sm first:border-t-0"
              >
                <dt className="[overflow-wrap:anywhere] text-muted-foreground">{item[0]}</dt>
                <dd className="[overflow-wrap:anywhere]" dir="auto">
                  {item[1]}
                </dd>
              </div>,
            ]
          : [],
      )}
    </dl>
  )
}
