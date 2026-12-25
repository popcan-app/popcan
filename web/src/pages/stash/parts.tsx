import {
  AppIcon,
  Button,
  cn,
  CopyButton,
  Dialog,
  DialogContent,
  IconButton,
  SecretValue,
  type DialogContentProps,
} from "@popcan/ui"
import { CreditCard, EyeOff, KeyRound, StickyNote, UserRound } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copyText, attempt } from "../../lib/act"
import type { Kind } from "./stash-model"

export const touch =
  "max-md:[&_button[data-variant]]:min-h-11 max-md:[&_button[data-variant]]:min-w-11 max-md:[&_[data-slot=input]]:min-h-11 max-md:[&_[data-slot=input]_button]:min-h-10! max-md:[&_[data-slot=select-trigger]]:min-h-11"

export const hairline = "[&_[data-slot=dialog-footer]]:border-t [&_[data-slot=dialog-footer]]:border-border"

const kindIcons = { card: CreditCard, persona: UserRound, key: KeyRound, note: StickyNote }

export function Mark({ item, large }: { item: { kind: Kind; name: string }; large?: boolean }) {
  if (item.kind === "login") return <AppIcon name={item.name} size={large ? "lg" : "md"} aria-hidden />
  const Icon = kindIcons[item.kind]
  return (
    <span
      aria-hidden
      className={cn("grid shrink-0 place-items-center text-muted-foreground", large ? "size-10" : "size-7")}
    >
      <Icon className={large ? "size-6" : "size-4.5"} strokeWidth={1.6} />
    </span>
  )
}

const COPIED_MS = 1600

export function useCopied() {
  const [copied, setCopied] = useState("")
  useEffect(() => {
    if (!copied) return undefined
    const timer = setTimeout(() => setCopied(""), COPIED_MS)
    return () => clearTimeout(timer)
  }, [copied])
  return {
    copied,
    copy: (id: string, value: string | (() => Promise<string>)) =>
      void attempt(async () => {
        await copyText(typeof value === "string" ? value : await value())
        setCopied(id)
      }),
  }
}

export function Section({ title, children, end }: { title: string; children: ReactNode; end?: ReactNode }) {
  return (
    <section className="grid min-w-0 gap-1">
      <div className="flex min-h-8 min-w-0 items-center gap-3">
        <h3 className="min-w-0 flex-1 text-title font-medium">{title}</h3>
        {end}
      </div>
      <div className="grid min-w-0 divide-y divide-border border-y border-border">{children}</div>
    </section>
  )
}

export function Line({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-h-12 min-w-0 grid-cols-[8.5rem_minmax(0,1fr)] items-center gap-x-4 py-1.5 text-sm max-md:grid-cols-1 max-md:gap-y-0.5 max-md:py-2">
      <span dir="auto" className="min-w-0 text-muted-foreground [overflow-wrap:anywhere] max-md:text-xs">
        {label}
      </span>
      <div className="min-w-0">{children}</div>
    </div>
  )
}

export function PlainLine({ label, value, end }: { label: string; value: string; end?: ReactNode }) {
  const { copied, copy } = useCopied()
  return (
    <Line label={label}>
      <div className="flex min-w-0 items-center gap-2">
        <span dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere] select-text">
          {value}
        </span>
        {end}
        <CopyButton
          {...kitProps.copyButton}
          copyLabel={t("stash.copy.field", { label })}
          copied={copied !== ""}
          onClick={() => copy("v", value)}
        />
      </div>
    </Line>
  )
}

export interface Hidden {
  /** Undefined until the owner asked to see it */
  value: string | undefined
  onShow: () => void
  onHide: () => void
  read: () => Promise<string>
}

export function SecretLine({
  label,
  hidden,
  end,
  long,
}: {
  label: string
  hidden: Hidden
  end?: ReactNode
  /** A text of several lines, shown whole */
  long?: boolean
}) {
  const { copied, copy } = useCopied()
  if (hidden.value === "")
    return (
      <Line label={label}>
        <span className="text-muted-foreground">{t("stash.join.none")}</span>
      </Line>
    )
  if (long && hidden.value !== undefined)
    return (
      <Line label={label}>
        <div className="flex min-w-0 items-start gap-2 py-1">
          <p
            dir="auto"
            className="min-w-0 flex-1 leading-normal [overflow-wrap:anywhere] whitespace-pre-wrap select-text"
          >
            {hidden.value}
          </p>
          <IconButton size="sm" label={t("stash.hide.field", { label })} onClick={hidden.onHide}>
            <EyeOff aria-hidden />
          </IconButton>
          <CopyButton
            {...kitProps.copyButton}
            copyLabel={t("stash.copy.field", { label })}
            copied={copied !== ""}
            onClick={() => copy("s", hidden.read)}
          />
        </div>
      </Line>
    )
  return (
    <Line label={label}>
      <div className="flex min-w-0 items-center gap-2">
        <SecretValue
          {...kitProps.secretValue}
          className="flex-1"
          label={label}
          value={hidden.value ?? ""}
          revealed={hidden.value !== undefined}
          onRevealedChange={(open) => (open ? hidden.onShow() : hidden.onHide())}
          onCopy={() => copy("s", hidden.read)}
          copied={copied !== ""}
          revealLabel={t("stash.show.field", { label })}
          hideLabel={t("stash.hide.field", { label })}
          copyLabel={t("stash.copy.field", { label })}
        />
        {end}
      </div>
    </Line>
  )
}

export function Ask({
  onClose,
  children,
  ...props
}: Omit<DialogContentProps, "children"> & { onClose: () => void; children?: ReactNode }) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent {...kitProps.dialogContent} {...props} className={cn(touch, props.className)}>
        {children}
      </DialogContent>
    </Dialog>
  )
}

export function Cancel({ onClick }: { onClick: () => void }) {
  return (
    <Button variant="ghost" onClick={onClick}>
      {t("common.action.cancel")}
    </Button>
  )
}
