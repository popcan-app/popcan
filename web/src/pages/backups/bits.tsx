import {
  Button,
  cn,
  Dialog,
  DialogContent,
  Field,
  SettingsRow,
  StatusDot,
  Textarea,
  type ButtonProps,
  type DialogContentProps,
  type Status,
} from "@popcan/ui"
import { Check, ChevronRight, Copy } from "lucide-react"
import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import { clock, dayOf, shortDate } from "../../lib/format"
import { followLink } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"

const nearDay = (at: number, now: number) => {
  const day = dayOf(at, now)
  return day === "earlier" ? "date" : day
}

/** A moment inside a sentence. */
export const momentOf = (at: number, now: number): string =>
  t(`backups.when.${nearDay(at, now)}`, { date: shortDate(at), time: clock(at) })

/** A moment as the name of a row. */
export const rowTime = (at: number, now: number): string =>
  t(`backups.row.${nearDay(at, now)}`, { date: shortDate(at), time: clock(at) })

export const Column = ({ children }: { children: ReactNode }) => (
  <div className="mx-auto grid w-full max-w-180 min-w-0 gap-12 px-6 pt-14 pb-20 max-md:gap-10 max-md:px-4 max-md:pt-8 max-md:pb-14">
    {children}
  </div>
)

export const alertClass = "max-md:[&_[data-slot=button]]:min-h-11 max-md:[&_[data-slot=button]]:flex-1"

/** A choice at the end of a row. */
export const pick =
  "-me-2 border-transparent bg-transparent text-muted-foreground shadow-none inset-ring-0 hover:bg-hover hover:text-foreground max-md:min-h-11"

export function Act({ className, variant = "ghost", ...props }: ButtonProps) {
  return (
    <Button
      variant={variant}
      className={cn(
        "min-h-8 rounded-lg px-3",
        variant === "ghost" && "bg-hover",
        "max-md:min-h-11 max-md:px-4",
        className,
      )}
      {...props}
    />
  )
}

/** What matters now, in one sentence, with the one thing to do about it. */
export function Hero({
  title,
  status,
  actions,
  children,
  below,
}: {
  title: string
  status?: Status
  actions?: ReactNode
  children?: ReactNode
  below?: ReactNode
}) {
  const ref = useRef<HTMLHeadingElement>(null)
  const before = useRef(title)
  useEffect(() => {
    if (before.current !== title && !document.querySelector("[role=dialog], [role=alertdialog]")) ref.current?.focus()
    before.current = title
  }, [title])
  return (
    <header className="grid min-w-0 gap-5">
      <div className="grid min-w-0 gap-2.5">
        <h2
          ref={ref}
          tabIndex={-1}
          className="text-3xl font-medium tracking-tight text-balance outline-hidden [overflow-wrap:anywhere] max-md:text-2xl"
        >
          {status && <StatusDot status={status} label={null} className="me-3 size-2.5 -translate-y-1" />}
          {title}
        </h2>
        {children && <div className="grid max-w-[60ch] gap-2 text-base text-muted-foreground">{children}</div>}
      </div>
      {below}
      {actions && <div className="flex min-w-0 flex-wrap items-center gap-2">{actions}</div>}
    </header>
  )
}

export function Section({
  title,
  hint,
  end,
  children,
}: {
  title: string
  hint?: ReactNode
  end?: ReactNode
  children: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-3">
      <div className="grid min-w-0 gap-1">
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <h2 id={id} className="text-title font-medium">
            {title}
          </h2>
          {end}
        </div>
        {hint && <div className="max-w-[62ch] text-sm text-muted-foreground">{hint}</div>}
      </div>
      {children}
    </section>
  )
}

export const Rows = ({ children, className }: { children: ReactNode; className?: string }) => (
  <ul className={cn("grid min-w-0 divide-y divide-border border-y border-border", className)}>{children}</ul>
)

export function Row({
  label,
  hint,
  value,
  children,
}: {
  label: ReactNode
  hint?: ReactNode
  value?: ReactNode
  children?: ReactNode
}) {
  const inHint = useNarrow() && value !== undefined && children !== undefined
  return (
    <li className="min-w-0">
      <SettingsRow
        label={label}
        description={
          inHint ? (
            <>
              <span className="block text-foreground">{value}</span>
              {hint}
            </>
          ) : (
            hint
          )
        }
        className="min-h-13 gap-x-6 px-0 py-2.5 tabular-nums max-md:gap-x-4 max-md:[&>div:first-child]:basis-32"
      >
        {value !== undefined && !inHint && (
          <span className={cn("text-sm text-muted-foreground", children !== undefined && "me-2")}>{value}</span>
        )}
        {children}
      </SettingsRow>
    </li>
  )
}

interface OpenProps {
  icon?: ReactNode
  label: ReactNode
  hint?: ReactNode
  value?: ReactNode
}

/** A row that opens a page or a dialog. */
export function Open({ icon, label, hint, value, ...to }: OpenProps & ({ href: string } | { onOpen: () => void })) {
  const className =
    "group flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
  const inside = (
    <>
      {icon && <span className="shrink-0 text-muted-foreground [&_svg]:size-5">{icon}</span>}
      <span className="grid min-w-0 flex-1 gap-px">
        <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">{label}</span>
        {hint && <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{hint}</span>}
      </span>
      {value && (
        <span className="max-w-[45%] shrink-0 text-end text-sm text-muted-foreground tabular-nums">{value}</span>
      )}
      <ChevronRight
        aria-hidden
        className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none rtl:-scale-x-100"
      />
    </>
  )
  return (
    <li className="min-w-0">
      {"href" in to ? (
        <a href={to.href} onClick={followLink} className={className}>
          {inside}
        </a>
      ) : (
        <button type="button" onClick={to.onOpen} className={className}>
          {inside}
        </button>
      )}
    </li>
  )
}

export function Dlg({
  onClose,
  children,
  footer,
  ...props
}: Omit<DialogContentProps, "children"> & { onClose: () => void; children?: ReactNode }) {
  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        showClose={!footer}
        footer={footer}
        className="max-md:[&_[data-slot=dialog-footer]>button]:min-h-11 max-md:[&_[data-slot=dialog-footer]>button]:flex-1"
        {...props}
      >
        {children && <div className="grid min-w-0 gap-5 py-2">{children}</div>}
      </DialogContent>
    </Dialog>
  )
}

export function KeyBox({
  label,
  hint,
  error,
  value,
  onChange,
}: {
  label: string
  hint?: string
  error?: string
  value: string
  onChange: (value: string) => void
}) {
  return (
    <Field
      label={label}
      description={hint}
      error={error}
      className="[&_[data-slot=field-label]]:text-sm [&_[data-slot=field-label]]:text-foreground"
    >
      <Textarea
        rows={3}
        dir="ltr"
        value={value}
        maxLength={256}
        autoComplete="off"
        autoCapitalize="characters"
        spellCheck={false}
        translate="no"
        onChange={(e) => onChange(e.target.value)}
        className="resize-none font-mono text-base"
      />
    </Field>
  )
}

export const Note = ({ children }: { children: ReactNode }) => (
  <p className="max-w-[62ch] text-sm text-muted-foreground">{children}</p>
)

export const Pair = ({ items }: { items: readonly (readonly [string, string])[] }) => (
  <ul className="grid gap-3">
    {items.map(([name, text]) => (
      <li key={name} className="grid gap-0.5">
        <span className="text-sm">{name}</span>
        <span className="text-sm text-muted-foreground">{text}</span>
      </li>
    ))}
  </ul>
)

export const RESTART = "podman restart popcan"

export function Command({ text, label = t("backups.command") }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div
      role="group"
      aria-label={label}
      className="flex min-h-12 min-w-0 items-center gap-2 rounded-xl bg-hover ps-4 pe-1.5"
    >
      <code
        dir="ltr"
        className="min-w-0 flex-1 py-2.5 font-mono text-sm text-foreground select-all [overflow-wrap:anywhere]"
      >
        {text}
      </code>
      <Act className="bg-transparent" onClick={() => copy(text, () => setCopied(true))}>
        {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
        {t(copied ? "backups.key.show.copied" : "common.action.copy")}
      </Act>
    </div>
  )
}
