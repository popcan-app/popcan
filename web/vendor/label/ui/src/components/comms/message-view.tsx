import { Download, FileText } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { ContactAvatar } from "./contact-avatar"
import { formatBytes } from "../data-display/files"
import { plainBody, previewText } from "./comms-format"

export interface MailAddress {
  name?: string
  address: string
}

export interface MailAttachment {
  id: string
  name: string
  size?: number
  type?: string
}

export type MessageViewState = "ready" | "loading" | "error"

export interface MessageViewProps extends Omit<ComponentProps<"article">, "children"> {
  subject: string
  from: MailAddress
  to?: readonly MailAddress[]
  cc?: readonly MailAddress[]
  time: string
  dateTime?: string
  body: string
  attachments?: readonly MailAttachment[]
  onOpenAttachment?: (id: string) => void
  actions?: ReactNode
  notice?: ReactNode
  footer?: ReactNode
  state?: MessageViewState
  error?: ReactNode
  onRetry?: () => void
  maxBodyChars?: number
  maxRecipients?: number
  maxAttachments?: number
  noSubjectLabel?: string
  emptyBodyLabel?: string
  truncatedLabel?: string
  toLabel?: string
  ccLabel?: string
  attachmentsLabel?: string
  loadingLabel?: string
  openAttachmentLabel?: (name: string) => string
  moreLabel?: (count: number) => string
}

const noAddresses: readonly MailAddress[] = []
const noAttachments: readonly MailAttachment[] = []

export interface MessageViewLabels {
  noSubjectLabel: string
  emptyBodyLabel: string
  truncatedLabel: string
  toLabel: string
  ccLabel: string
  attachmentsLabel: string
  loadingLabel: string
  openAttachmentLabel: (name: string) => string
  moreLabel: (count: number) => string
}

export const messageViewLabels: MessageViewLabels = {
  noSubjectLabel: "(no subject)",
  emptyBodyLabel: "This message has no text.",
  truncatedLabel: "The rest of this message is not shown.",
  toLabel: "To",
  ccLabel: "Cc",
  attachmentsLabel: "Attachments",
  loadingLabel: "Loading",
  openAttachmentLabel: (name) => `Open ${name}`,
  moreLabel: (count) => `and ${count} more`,
}

function addressText(entry: MailAddress): string {
  const name = entry.name ? previewText(entry.name, 200) : ""
  const address = previewText(entry.address, 254)
  return name ? `${name} <${address}>` : address
}

export function uniqueAddresses(list: readonly MailAddress[], max: number): { shown: MailAddress[]; hidden: number } {
  const seen = new Set<string>()
  const unique: MailAddress[] = []
  for (const entry of list) {
    const key = entry.address.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    unique.push(entry)
  }
  return { shown: unique.slice(0, max), hidden: Math.max(0, unique.length - max) }
}

function Recipients({
  label,
  list,
  max,
  moreLabel,
}: {
  label: string
  list: readonly MailAddress[]
  max: number
  moreLabel: (count: number) => string
}) {
  const { shown, hidden } = uniqueAddresses(list, max)
  return (
    <div className="flex min-w-0 gap-1.5 text-xs">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 [overflow-wrap:anywhere]">
        {shown.map((entry, index) => (
          <span key={entry.address} dir="auto" title={addressText(entry)}>
            {index > 0 && ", "}
            {(entry.name ? previewText(entry.name, 200) : "") || previewText(entry.address, 254)}
          </span>
        ))}
        {hidden > 0 && <span className="text-muted-foreground">{` ${moreLabel(hidden)}`}</span>}
      </dd>
    </div>
  )
}

function LoadingView({ label, className, ...props }: { label: string } & ComponentProps<"div">) {
  return (
    <div
      data-slot="message-view"
      data-state="loading"
      role="status"
      aria-label={label}
      className={cn("grid min-w-0 content-start gap-3 px-5.5 pt-3.5 pb-7", className)}
      {...props}
    >
      <Skeleton className="h-6 w-3/5" />
      <div className="flex items-center gap-2.5">
        <Skeleton className="size-9 rounded-full" />
        <div className="grid flex-1 gap-1.5">
          <Skeleton className="w-1/3" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      </div>
      <Skeleton className="w-full" />
      <Skeleton className="w-11/12" />
      <Skeleton className="w-4/5" />
    </div>
  )
}

function MessageView({
  subject,
  from,
  to = noAddresses,
  cc = noAddresses,
  time,
  dateTime,
  body,
  attachments = noAttachments,
  onOpenAttachment,
  actions,
  notice,
  footer,
  state = "ready",
  error,
  onRetry,
  maxBodyChars = 100_000,
  maxRecipients = 20,
  maxAttachments = 50,
  noSubjectLabel = messageViewLabels.noSubjectLabel,
  emptyBodyLabel = messageViewLabels.emptyBodyLabel,
  truncatedLabel = messageViewLabels.truncatedLabel,
  toLabel = messageViewLabels.toLabel,
  ccLabel = messageViewLabels.ccLabel,
  attachmentsLabel = messageViewLabels.attachmentsLabel,
  loadingLabel = messageViewLabels.loadingLabel,
  openAttachmentLabel = messageViewLabels.openAttachmentLabel,
  moreLabel = messageViewLabels.moreLabel,
  className,
  ...props
}: MessageViewProps) {
  const headingId = useId()
  const attachmentsId = useId()
  if (state === "loading") return <LoadingView label={loadingLabel} className={className} />
  if (state === "error") {
    return (
      <div data-slot="message-view" data-state="error" className={cn("grid min-w-0 content-start p-4", className)}>
        <LoadError description={error} onRetry={onRetry} />
      </div>
    )
  }
  const title = previewText(subject, 500) || noSubjectLabel
  const fromName = from.name ? previewText(from.name, 200) : ""
  const fromAddress = previewText(from.address, 254)
  const text = plainBody(body, maxBodyChars)
  const files = attachments.slice(0, Math.max(0, maxAttachments))
  const recipientMax = Math.max(1, Math.floor(maxRecipients))
  return (
    <article
      data-slot="message-view"
      data-state="ready"
      aria-labelledby={headingId}
      className={cn("grid max-w-180 min-w-0 content-start gap-3 px-5.5 pt-3.5 pb-7", className)}
      {...props}
    >
      {actions && (
        <div data-slot="message-view-actions" className="-mx-1.5 flex min-w-0 flex-wrap items-center gap-0.5">
          {actions}
        </div>
      )}
      <h2
        id={headingId}
        dir="auto"
        className="min-w-0 text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
      >
        {title}
      </h2>
      <header data-slot="message-view-header" className="grid min-w-0 gap-2">
        <div className="flex min-w-0 items-center gap-2.5">
          <ContactAvatar name={fromName || fromAddress} seed={fromAddress} size="lg" />
          <div className="grid min-w-0 flex-1">
            <span dir="auto" className="min-w-0 truncate text-sm font-medium" title={fromName || fromAddress}>
              {fromName || fromAddress}
            </span>
            {fromName && (
              <span className="min-w-0 truncate font-mono text-2xs text-muted-foreground" title={fromAddress}>
                {fromAddress}
              </span>
            )}
          </div>
          <time dateTime={dateTime} className="shrink-0 text-xs whitespace-nowrap text-muted-foreground tabular-nums">
            {time}
          </time>
        </div>
        {(to.length > 0 || cc.length > 0) && (
          <dl className="grid min-w-0 gap-0.5">
            {to.length > 0 && <Recipients label={toLabel} list={to} max={recipientMax} moreLabel={moreLabel} />}
            {cc.length > 0 && <Recipients label={ccLabel} list={cc} max={recipientMax} moreLabel={moreLabel} />}
          </dl>
        )}
      </header>
      {notice}
      {text.text.trim() ? (
        <div
          data-slot="message-view-body"
          dir="auto"
          className="min-w-0 text-base leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]"
        >
          {text.text}
        </div>
      ) : (
        <p data-slot="message-view-body" className="text-sm text-muted-foreground">
          {emptyBodyLabel}
        </p>
      )}
      {text.truncated && (
        <p data-slot="message-view-truncated" className="text-xs text-muted-foreground">
          {truncatedLabel}
        </p>
      )}
      {files.length > 0 && (
        <section aria-labelledby={attachmentsId} className="grid min-w-0 gap-1.5">
          <h3 id={attachmentsId} className="text-xs font-semibold text-muted-foreground">
            {attachmentsLabel}
          </h3>
          <ul className="flex min-w-0 flex-wrap gap-1.5">
            {files.map((file) => {
              const name = previewText(file.name, 255) || file.id
              const meta = [file.type, file.size === undefined ? undefined : formatBytes(file.size)]
                .filter(Boolean)
                .join(" · ")
              const content = (
                <>
                  <FileText aria-hidden className="size-4 shrink-0 text-muted-foreground" />
                  <span className="grid min-w-0 text-start">
                    <span dir="auto" className="min-w-0 truncate text-xs font-medium" title={name}>
                      {name}
                    </span>
                    {meta && (
                      <span className="min-w-0 truncate text-2xs text-muted-foreground tabular-nums">{meta}</span>
                    )}
                  </span>
                  {onOpenAttachment && <Download aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />}
                </>
              )
              const itemClass =
                "flex max-w-64 min-w-0 items-center gap-2 rounded-lg bg-surface-2 px-2.5 py-1.5 outline-hidden focus-visible:outline-2 focus-visible:outline-ring"
              return (
                <li key={file.id} className="min-w-0 max-w-full">
                  {onOpenAttachment ? (
                    <button
                      type="button"
                      data-slot="message-view-attachment"
                      aria-label={openAttachmentLabel(name)}
                      onClick={() => onOpenAttachment(file.id)}
                      className={cn(itemClass, "max-w-full not-disabled:hover:bg-hover")}
                    >
                      {content}
                    </button>
                  ) : (
                    <span data-slot="message-view-attachment" className={cn(itemClass, "max-w-full")}>
                      {content}
                    </span>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
      )}
      {footer && (
        <div data-slot="message-view-footer" className="min-w-0">
          {footer}
        </div>
      )}
    </article>
  )
}

export { MessageView }
