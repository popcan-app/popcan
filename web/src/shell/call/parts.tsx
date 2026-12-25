import { CallFace, CallHead, cn, formatDuration, IconButton, type CallFaceProps, type CallHeadProps } from "@popcan/ui"
import { Check, ChevronDown, Copy, X } from "lucide-react"
import { useEffect, useEffectEvent, useState, type ReactNode } from "react"
import { t } from "../../i18n"
import { kit } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import type { Call } from "../../lib/call-wire"
import type { PhoneClient, PhoneSnapshot } from "../../lib/phone"
import { useNow } from "../../lib/use-now"

export interface CallProps {
  client: PhoneClient
  snapshot: PhoneSnapshot
  call: Call
  /** The name of the line it is on. */
  line: string
  small: boolean
  onSmall: (small: boolean) => void
}

export const nameOf = (c: Pick<Call, "name" | "number" | "wait">): string =>
  c.wait ? t("callcard.code.title") : c.name || c.number || t("callcard.hidden")

/** Runs something once after a while, as long as `on` stays true. */
export function useLater(on: boolean, ms: number, run: () => void) {
  const latest = useEffectEvent(run)
  useEffect(() => {
    if (!on) return undefined
    const id = setTimeout(() => latest(), ms)
    return () => clearTimeout(id)
  }, [on, ms])
}

export function Face({ call, ...props }: { call: Pick<Call, "name" | "number"> } & Partial<CallFaceProps>) {
  return <CallFace name={call.name ?? ""} seed={call.number ?? ""} {...props} />
}

export function Head({ name, ...props }: CallHeadProps) {
  return <CallHead name={name} openLabel={kit.callCard.showCall(name)} {...props} />
}

export function Corner({
  className,
  ...props
}: {
  label: string
  onClick: () => void
  disabled?: boolean
  children: ReactNode
  className?: string
}) {
  return <IconButton size="lg" className={cn("size-10 shrink-0 rounded-full max-md:size-11", className)} {...props} />
}

export const Dismiss = ({ onClick, label = t("callcard.dismiss") }: { onClick: () => void; label?: string }) => (
  <Corner label={label} onClick={onClick}>
    <X aria-hidden />
  </Corner>
)

export const Smaller = ({ onClick }: { onClick: () => void }) => (
  <Corner label={t("callcard.small")} onClick={onClick}>
    <ChevronDown aria-hidden />
  </Corner>
)

export const Say = ({ children, role }: { children: ReactNode; role?: "status" | "alert" }) => (
  <p role={role} className="px-1 text-sm text-pretty text-muted-foreground [overflow-wrap:anywhere]">
    {children}
  </p>
)

/** How long a call has been going on, by the server's clock. */
export function Timer({ since, clockMs }: { since: number | undefined; clockMs: number }) {
  const now = useNow(1000)
  return (
    <span role="timer" className="shrink-0 tabular-nums">
      {formatDuration(since ? (now + clockMs - since) / 1000 : 0)}
    </span>
  )
}

export function NumberToCopy({ number }: { number: string }) {
  const [copied, setCopied] = useState(false)
  useLater(copied, 2000, () => setCopied(false))
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span dir="ltr" className="min-w-0 truncate tabular-nums">
        {number}
      </span>
      <button
        type="button"
        aria-label={copied ? t("callcard.number.copied") : t("callcard.number.copy")}
        onClick={() => copy(number, () => setCopied(true))}
        className="relative grid size-5 shrink-0 place-items-center rounded-sm outline-hidden after:absolute after:-inset-3 hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring [&_svg]:size-3.5"
      >
        {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
      </button>
    </span>
  )
}
