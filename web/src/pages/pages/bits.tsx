import { Button, Checkbox, cn, CopyButton, StatusDot, type ButtonProps } from "@popcan/ui"
import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import type { SharedPage } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copyText } from "../../lib/act"
import { shareState, type Right } from "./shared-model"

export const tap = "max-md:min-h-11!"

export function Act({ className, ...props }: ButtonProps) {
  return <Button variant="ghost" className={cn("min-h-8 bg-hover px-3", tap, className)} {...props} />
}

export function Main({ className, ...props }: ButtonProps) {
  return (
    <Button
      variant="neutral"
      size="lg"
      className={cn("px-5", props.variant === "ghost" && "bg-hover", tap, className)}
      {...props}
    />
  )
}

export function Column({ width = "max-w-180", children }: { width?: string; children: ReactNode }) {
  return (
    <div
      className={cn(
        "mx-auto grid w-full min-w-0 content-start gap-10 px-6 pt-12 pb-20 max-md:gap-8 max-md:px-4 max-md:pt-6 max-md:pb-12",
        width,
      )}
    >
      {children}
    </div>
  )
}

export function Big({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="grid min-w-0 gap-2.5">
      <h2 className="text-3xl leading-[1.15] font-medium tracking-tight text-balance [overflow-wrap:anywhere] max-md:text-2xl">
        {title}
      </h2>
      {children && (
        <p className="max-w-130 text-base text-pretty [overflow-wrap:anywhere] text-muted-foreground" dir="auto">
          {children}
        </p>
      )}
    </div>
  )
}

export function Part({ title, end, children }: { title: string; end?: ReactNode; children: ReactNode }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0">
      <div className="flex min-h-9 min-w-0 items-center justify-between gap-3 border-b border-border pb-2">
        <h2 id={id} className="min-w-0 text-title font-medium">
          {title}
        </h2>
        {end}
      </div>
      {children}
    </section>
  )
}

export function Note({
  title,
  tone = "warn",
  children,
  end,
}: {
  title: string
  tone?: "warn" | "off"
  children: ReactNode
  end?: ReactNode
}) {
  return (
    <div
      className={cn(
        "flex min-w-0 items-center gap-x-5 gap-y-3 border-s-2 ps-4 max-md:flex-wrap",
        tone === "warn" ? "border-warn" : "border-control",
      )}
    >
      <div className="grid min-w-0 flex-1 gap-0.5 max-md:basis-full">
        <h2 className="text-title font-medium">{title}</h2>
        <p className="text-sm text-pretty [overflow-wrap:anywhere] text-muted-foreground">{children}</p>
      </div>
      {end}
    </div>
  )
}

const SHOWN_HOSTS = 3

function Hosts({ hosts }: { hosts: readonly string[] }) {
  const [all, setAll] = useState(false)
  const first = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    if (all) first.current?.focus({ preventScroll: true })
  }, [all])
  const rest = hosts.length - SHOWN_HOSTS
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 pt-0.5 text-sm">
      {(all ? hosts : hosts.slice(0, SHOWN_HOSTS)).map((host, i) => (
        <span
          key={host}
          ref={i === SHOWN_HOSTS ? first : undefined}
          tabIndex={i === SHOWN_HOSTS ? -1 : undefined}
          className="font-medium outline-hidden [overflow-wrap:anywhere]"
          dir="ltr"
        >
          {host}
        </span>
      ))}
      {!all && rest > 0 && (
        <button
          type="button"
          className="min-h-8 rounded-sm px-1 underline underline-offset-4 outline-hidden focus-visible:outline-2 focus-visible:outline-ring max-md:min-h-11"
          onClick={() => setAll(true)}
        >
          {t("pages.shared.hosts.more", { count: rest })}
        </button>
      )}
    </span>
  )
}

export function Rights({ items, big }: { items: readonly Right[]; big?: boolean }) {
  return (
    <ul className="grid min-w-0">
      {items.map(({ id, label, detail, hosts }) => (
        <li
          key={id}
          className={cn(
            "grid min-w-0 gap-0.5 border-b py-3 [overflow-wrap:anywhere] last:border-b-0",
            big ? "border-foreground/12" : "border-border",
          )}
        >
          <span className={cn("font-medium", big ? "text-md" : "text-base")}>{label}</span>
          {detail && (
            <span className={cn("text-sm", big ? "text-foreground/80" : "text-muted-foreground")}>{detail}</span>
          )}
          {hosts && hosts.length > 0 && <Hosts hosts={hosts} />}
        </li>
      ))}
    </ul>
  )
}

export function StateWords({ page, className }: { page: SharedPage; className?: string }) {
  const state = shareState(page)
  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      <StatusDot status={state === "public" ? "ok" : "off"} label={null} />
      {t(`pages.shared.state.${state}`)}
    </span>
  )
}

export function Agree({
  checked,
  disabled,
  onChange,
}: {
  checked: boolean
  disabled?: boolean
  onChange: (on: boolean) => void
}) {
  const id = useId()
  return (
    <div className="flex min-h-11 min-w-0 items-center gap-3">
      <Checkbox
        id={id}
        checked={checked}
        disabled={disabled}
        onCheckedChange={(v) => onChange(v === true)}
        className="size-5"
      />
      <label
        htmlFor={id}
        className={cn("min-w-0 flex-1 py-2.5 text-base font-medium", disabled && "text-muted-foreground")}
      >
        {t("pages.shared.warning.accept")}
      </label>
    </div>
  )
}

/** Copies, and says so only when it did. A failure shows in the panel's error line. */
export function useCopyOnce(value: string): { copied: boolean; copy: () => void } {
  const [copied, setCopied] = useState<string>()
  return {
    copied: copied === value,
    copy: () => void attempt(() => copyText(value).then(() => setCopied(value))),
  }
}

export function Copy({ value, label }: { value: string; label: string }) {
  const { copied, copy } = useCopyOnce(value)
  return (
    <CopyButton
      {...kitProps.copyButton}
      size="lg"
      copied={copied}
      copyLabel={label}
      className="max-md:size-11"
      onClick={copy}
    />
  )
}

export const Feet = ({ children }: { children: ReactNode }) => (
  <div className="flex min-w-0 flex-wrap items-center gap-2">{children}</div>
)
