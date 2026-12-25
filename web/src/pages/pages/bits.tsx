import { Button, Checkbox, cn, CopyButton, StatusDot, type ButtonProps } from "@popcan/ui"
import { useId, useState, type ReactNode } from "react"
import type { SharedPage } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copyText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { onThisComputer } from "../address/address-model"
import { settingsPath } from "../settings/map"
import { shareState } from "./shared-model"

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

/** Says that nobody else can open the pages, when their host is a name of this computer. */
export function OnlyHere({ host }: { host: string }) {
  if (!onThisComputer(`http://${host}`)) return null
  return (
    <Note
      title={t("pages.shared.here.title")}
      end={<Act onClick={() => navigate(settingsPath("address"))}>{t("pages.shared.here.open")}</Act>}
    >
      {t("pages.shared.here.about")}
    </Note>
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
