import { Button, cn, CopyButton, CopyField, LoadError, StatusDot, type ButtonProps, type Status } from "@popcan/ui"
import { ExternalLink } from "lucide-react"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import { useNarrow } from "../../lib/use-narrow"
import type { Query } from "../../lib/use-query"
import { useHead } from "../settings/head"
import type { Place } from "./address-model"

const COPIED_MS = 2_000

/** Stands in for a page whose first answers did not come. */
export function Unread({ of }: { of: readonly Query<unknown>[] }) {
  const lost = of.filter((q) => q.error && q.data === undefined)
  if (lost.length === 0) return null
  return (
    <LoadError
      {...kitProps.loadError}
      onRetry={() => {
        for (const q of lost) q.reload()
      }}
    />
  )
}

export function useCopied() {
  const [copied, setCopied] = useState("")
  useEffect(() => {
    if (!copied) return undefined
    const timer = setTimeout(() => setCopied(""), COPIED_MS)
    return () => clearTimeout(timer)
  }, [copied])
  return [
    copied,
    (value: string, done?: () => void) =>
      copy(value, () => {
        setCopied(value)
        done?.()
      }),
  ] as const
}

export function Act({ className, size = "lg", variant = "ghost", ...props }: ButtonProps) {
  return <Button size={size} variant={variant} className={cn("text-sm max-md:min-h-11", className)} {...props} />
}

export function Outside({
  href,
  variant,
  children,
}: {
  href: string
  variant?: ButtonProps["variant"]
  children: ReactNode
}) {
  return (
    <Act asChild variant={variant} className="justify-self-start">
      <a href={href} target="_blank" rel="noopener noreferrer">
        <ExternalLink aria-hidden />
        <span className="min-w-0 truncate">{children}</span>
      </a>
    </Act>
  )
}

export function Text({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <p className={cn("max-w-[62ch] min-w-0 text-base text-muted-foreground [overflow-wrap:anywhere]", className)}>
      {children}
    </p>
  )
}

export function StatusLine({ status, children, action }: { status: Status; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex min-h-9 min-w-0 flex-wrap items-center gap-x-4 gap-y-2 md:-mt-7">
      <p role="status" className="flex min-w-0 flex-1 basis-56 items-baseline gap-2.5 text-base text-muted-foreground">
        <StatusDot status={status} label={null} className="-translate-y-px" />
        <span className="min-w-0 [overflow-wrap:anywhere]">{children}</span>
      </p>
      {action}
    </div>
  )
}

export function Section({
  title,
  as: Tag = "h3",
  children,
  className,
}: {
  title: string
  as?: "h2" | "h3"
  children: ReactNode
  className?: string
}) {
  return (
    <section className={cn("grid min-w-0 gap-2", className)}>
      <Tag className="text-title font-medium">{title}</Tag>
      {children}
    </section>
  )
}

export function Rows({ children }: { children: ReactNode }) {
  return <dl className="grid min-w-0 divide-y divide-border border-y border-border">{children}</dl>
}

export function Row({
  label,
  note,
  children,
  end,
}: {
  label: string
  note?: ReactNode
  children: ReactNode
  end?: ReactNode
}) {
  return (
    <div className="grid min-h-14 min-w-0 grid-cols-[9.5rem_minmax(0,1fr)] items-center gap-x-4 gap-y-0.5 py-2.5 max-md:grid-cols-1 max-md:py-3">
      <dt className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
        {label}
      </dt>
      <dd className="flex min-w-0 items-center gap-2">
        <div className="grid min-w-0 flex-1 gap-0.5 text-base">
          <div className="min-w-0 [overflow-wrap:anywhere]">{children}</div>
          {note && <div className="text-sm text-muted-foreground">{note}</div>}
        </div>
        {end}
      </dd>
    </div>
  )
}

export function AddressRow({ label, address, note }: { label: string; address: string; note?: ReactNode }) {
  const [copied, setCopied] = useCopied()
  return (
    <Row
      label={label}
      note={note}
      end={
        <span className="flex shrink-0 items-center gap-0.5">
          <CopyButton
            {...kitProps.copyButton}
            copied={copied === address}
            copyLabel={t("settings.address.copy", { what: label })}
            className="max-md:size-11"
            onClick={() => setCopied(address)}
          />
          <Button asChild variant="quiet" className="px-1.5 max-md:size-11">
            <a
              href={address}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={t("settings.address.open", { what: label })}
              title={t("settings.address.open", { what: label })}
            >
              <ExternalLink aria-hidden className="size-4" />
            </a>
          </Button>
        </span>
      }
    >
      <span dir="ltr" className="font-medium">
        {address}
      </span>
    </Row>
  )
}

export function HereRow({ place }: { place: Place }) {
  const label = t("settings.address.here.label")
  const note = t(`settings.address.here.${place.kind}`)
  return place.url ? (
    <AddressRow label={label} address={place.url} note={note} />
  ) : (
    <Row label={label} note={note}>
      {t("settings.address.here.unknown", { port: String(place.port) })}
    </Row>
  )
}

export function Value({ value, what, onCopy }: { value: string; what: string; onCopy?: () => void }) {
  const [copied, setCopied] = useCopied()
  return (
    <CopyField
      wrap
      {...kitProps.copyField}
      value={value}
      label={what}
      copied={copied === value}
      copyLabel={t("settings.address.copy", { what })}
      onCopy={() => setCopied(value, onCopy)}
      className="max-md:[&_button]:size-11"
    />
  )
}

export function Steps({ children }: { children: ReactNode }) {
  return <ol className="grid min-w-0 gap-8">{children}</ol>
}

export function Step({ n, title, children }: { n: number; title: string; children?: ReactNode }) {
  return (
    <li className="grid min-w-0 grid-cols-[1.5rem_minmax(0,1fr)] gap-x-3">
      <span aria-hidden className="text-title font-medium text-muted-foreground tabular-nums">
        {n}
      </span>
      <div className="grid min-w-0 gap-3">
        <h3 className="text-title font-medium">{title}</h3>
        {children}
      </div>
    </li>
  )
}

/** The name of a step or of a state of a page. A wide window shows it as the page's title, a narrow one under the name of the page. */
export function PageHead({ title, text, step }: { title: string; text?: string; step?: string }) {
  const narrow = useNarrow()
  const ref = useRef<HTMLHeadingElement>(null)
  const aside = step && <span className="text-sm text-muted-foreground tabular-nums">{step}</span>
  useHead(
    useMemo(
      () =>
        narrow
          ? undefined
          : {
              title,
              description: text,
              aside: step && <span className="text-sm text-muted-foreground tabular-nums">{step}</span>,
            },
      [narrow, title, text, step],
    ),
  )
  const before = useRef(title)
  useEffect(() => {
    if (before.current === title) return
    before.current = title
    const heading = ref.current ?? document.querySelector<HTMLElement>('[data-slot="settings-map-page"] h2')
    if (!heading) return
    heading.tabIndex = -1
    heading.focus()
  }, [title])
  if (!narrow) return null
  return (
    <header className="grid min-w-0 gap-2">
      {aside}
      <h3
        ref={ref}
        tabIndex={-1}
        className="text-2xl font-medium tracking-tight text-balance outline-hidden [overflow-wrap:anywhere]"
      >
        {title}
      </h3>
      {text && <Text>{text}</Text>}
    </header>
  )
}

/** The way in for a server that nobody else in the network can open. */
export function OnServer({ place }: { place: Place }) {
  return (
    <div className="grid min-w-0 gap-2.5">
      <Value
        value={`ssh -L ${place.port}:127.0.0.1:${place.port} you@your-server`}
        what={t("settings.address.only.copy")}
      />
      <Text className="text-sm">{t("settings.address.only.line", { address: `http://localhost:${place.port}` })}</Text>
    </div>
  )
}

export function NoOtherWay({ place }: { place: Place }) {
  return (
    <div className="grid min-w-0 gap-3 border-t border-border pt-3.5">
      <p>
        <span className="font-medium">{t("settings.address.only.off")}</span> {t("settings.address.only.text")}
      </p>
      <OnServer place={place} />
    </div>
  )
}

export const footer44 = "max-md:[&_[data-slot$=footer]_[data-slot=button]]:min-h-11"
