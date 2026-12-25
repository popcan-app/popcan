import { Button, cn, CopyButton, LineTag, type ButtonProps } from "@popcan/ui"
import { useEffect, useRef, useState, type ReactNode } from "react"
import type { NumbersLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import { shortLabel } from "../numbers/numbers-model"

export const touch = "max-md:min-h-11"
export const touchIcon = "max-md:size-11"
export const dialogTouch = "max-md:[&_[data-slot=dialog-footer]>button]:min-h-11"
export const alertTouch = "max-md:[&_[data-slot=alert-dialog-footer]>button]:min-h-11"

export function OnLine({ line, className }: { line: NumbersLine | undefined; className?: string }) {
  if (!line) return null
  return (
    <>
      <span className="sr-only">{t("callsp.recent.onLine")} </span>
      <LineTag
        label={shortLabel(line)}
        accent={line.accent}
        className={cn("bg-hover text-muted-foreground", className)}
      />
    </>
  )
}

/** A quiet button with a ground of its own. */
export function Soft({ className, ...props }: ButtonProps) {
  return <Button variant="ghost" className={cn("bg-hover", touch, className)} {...props} />
}

export function useCopied() {
  const [copied, setCopied] = useState<string>()
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  return {
    copied,
    copy: (id: string, text: string) =>
      copy(text, () => {
        setCopied(id)
        clearTimeout(timer.current)
        timer.current = setTimeout(() => setCopied(undefined), 1600)
      }),
  }
}

export function Copy({ value, label, className }: { value: string; label: string; className?: string }) {
  const c = useCopied()
  return (
    <CopyButton
      {...kitProps.copyButton}
      size="md"
      copyLabel={label}
      copied={c.copied !== undefined}
      className={cn(touchIcon, className)}
      onClick={() => c.copy("value", value)}
    />
  )
}

export function Digits({ value, label, className }: { value: string; label: string; className?: string }) {
  return (
    <span className="inline-flex max-w-full min-w-0 items-center gap-1.5">
      <span dir="ltr" className={cn("min-w-0 font-mono tabular-nums [overflow-wrap:anywhere]", className)}>
        {value}
      </span>
      <Copy value={value} label={label} />
    </span>
  )
}

export function Quiet({ children, className }: { children: ReactNode; className?: string }) {
  return <p className={cn("text-xs text-muted-foreground [overflow-wrap:anywhere]", className)}>{children}</p>
}

const two = (n: number) => String(n).padStart(2, "0")

/** Minutes and seconds, with hours when there are any. */
export function span(total: number): string {
  const s = Math.max(0, Math.floor(total))
  const minutes = Math.floor(s / 60)
  return minutes < 60 ? `${minutes}:${two(s % 60)}` : `${Math.floor(minutes / 60)}:${two(minutes % 60)}:${two(s % 60)}`
}
