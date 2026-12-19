import { Fingerprint, Plus } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Empty } from "../empty"
import { InlineConfirm } from "../inline-confirm"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import { SettingsIcon } from "./settings-layout"
import { formatAgo, formatDay, type DayFormat, type RelativeText } from "./settings"

const keyIcon = <Fingerprint />
const plusIcon = <Plus aria-hidden />

export interface PasskeyItem {
  id: string
  name: string
  createdAt: number
  lastUsedAt?: number | null
  current?: boolean
  icon?: ReactNode
}

export interface PasskeyListText {
  add: string
  remove: string
  removeQuestion: (name: string) => string
  cancel: string
  added: (day: string) => string
  used: (ago: string) => string
  neverUsed: string
  current: string
  lastOne: string
  more: (count: number) => string
  emptyTitle: string
  emptyDescription: string
  loading: string
  label: string
  relativeText: RelativeText
}

export const passkeyListLabels: PasskeyListText = {
  add: "Add a passkey",
  remove: "Remove",
  removeQuestion: (name) => `Remove ${name}? It can no longer sign in.`,
  cancel: "Cancel",
  added: (day) => `Added ${day}`,
  used: (ago) => `used ${ago.toLowerCase()}`,
  neverUsed: "never used",
  current: "This device",
  lastOne: "Add another passkey before removing your only one.",
  more: (count) => (count === 1 ? "1 more passkey is not shown" : `${count} more passkeys are not shown`),
  emptyTitle: "No passkeys",
  emptyDescription: "Add a passkey to sign in with your fingerprint, face or device PIN.",
  loading: "Loading passkeys",
  label: "Passkeys",
  relativeText: {
    never: "Never",
    justNow: "Just now",
    minutesAgo: (count) => `${count} min ago`,
    hoursAgo: (count) => `${count} h ago`,
    daysAgo: (count) => `${count} d ago`,
    noExpiry: "Never expires",
    expired: "Expired",
    expiresInMinutes: (count) => `Expires in ${count} min`,
    expiresInHours: (count) => `Expires in ${count} h`,
    expiresInDays: (count) => `Expires in ${count} d`,
  },
}

export interface PasskeyListProps extends Omit<ComponentProps<"section">, "title"> {
  passkeys: readonly PasskeyItem[]
  now: number
  label?: string
  onRemove?: (id: string) => void
  removingId?: string | null
  onAdd?: () => void
  adding?: boolean
  loading?: boolean
  error?: ReactNode
  onRetry?: () => void
  maxItems?: number
  day?: DayFormat
  text?: Partial<PasskeyListText>
  relativeText?: Partial<RelativeText>
}

function PasskeyList({
  passkeys,
  now,
  label: labelProp,
  onRemove,
  removingId = null,
  onAdd,
  adding = false,
  loading = false,
  error,
  onRetry,
  maxItems = 50,
  day,
  text: overrides,
  relativeText,
  className,
  ...props
}: PasskeyListProps) {
  const text = { ...passkeyListLabels, ...overrides }
  const relative = { ...text.relativeText, ...relativeText }
  const label = labelProp ?? text.label
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 0))
  const shown = passkeys.slice(0, cap)
  const hidden = passkeys.length - shown.length
  const onlyOne = passkeys.length === 1

  let body: ReactNode
  if (error) {
    body = <LoadError className="py-6" description={error} onRetry={onRetry} />
  } else if (loading) {
    body = (
      <div data-slot="passkey-list-loading" role="status" aria-label={text.loading} className="grid gap-px">
        {[0, 1].map((index) => (
          <div key={index} className="flex min-h-13 items-center gap-2.5 px-3 py-2">
            <Skeleton className="size-7.5 rounded-lg" />
            <div className="grid flex-1 gap-1.5">
              <Skeleton className="w-32" />
              <Skeleton className="h-3 w-40" />
            </div>
          </div>
        ))}
      </div>
    )
  } else if (shown.length === 0) {
    body = <Empty icon={keyIcon} title={text.emptyTitle} description={text.emptyDescription} className="py-6" />
  } else {
    body = (
      <ul data-slot="passkey-list-items" className="grid min-w-0 divide-y divide-border">
        {shown.map((passkey) => {
          const used =
            passkey.lastUsedAt === null || passkey.lastUsedAt === undefined
              ? text.neverUsed
              : text.used(formatAgo(passkey.lastUsedAt, now, relative))
          return (
            <li
              key={passkey.id}
              data-slot="passkey-list-item"
              className="flex min-h-13 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2 px-3 py-2"
            >
              <SettingsIcon tone="warn">{passkey.icon ?? <Fingerprint />}</SettingsIcon>
              <div className="grid min-w-0 flex-1 basis-32 gap-px leading-snug">
                <div className="flex min-w-0 items-center gap-2">
                  <span className="min-w-0 truncate text-sm font-medium" dir="auto" title={passkey.name}>
                    {passkey.name}
                  </span>
                  {passkey.current && (
                    <Tag size="sm" tone="ok">
                      {text.current}
                    </Tag>
                  )}
                </div>
                <span className="min-w-0 truncate text-xs text-muted-foreground tabular-nums">
                  {text.added(formatDay(passkey.createdAt, day))} · {used}
                </span>
              </div>
              {onRemove && (
                <InlineConfirm
                  className="ms-auto"
                  label={text.remove}
                  question={text.removeQuestion(passkey.name)}
                  confirmLabel={text.remove}
                  cancelLabel={text.cancel}
                  confirming={removingId === passkey.id}
                  disabled={onlyOne}
                  title={onlyOne ? text.lastOne : undefined}
                  onConfirm={() => onRemove(passkey.id)}
                />
              )}
            </li>
          )
        })}
      </ul>
    )
  }

  return (
    <section
      role="group"
      data-slot="passkey-list"
      aria-label={label}
      aria-busy={loading || undefined}
      className={cn("grid min-w-0 overflow-hidden rounded-lg border border-border bg-surface", className)}
      {...props}
    >
      {body}
      {(hidden > 0 || (onRemove && onlyOne && !loading && !error) || onAdd) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2.5 border-t border-border px-3 py-2 text-xs">
          {onAdd && (
            <Button size="sm" loading={adding} onClick={onAdd}>
              {plusIcon}
              {text.add}
            </Button>
          )}
          {onRemove && onlyOne && !loading && !error && (
            <span data-slot="passkey-list-last" className="min-w-0 flex-1 text-muted-foreground">
              {text.lastOne}
            </span>
          )}
          {hidden > 0 && <span className="min-w-0 text-muted-foreground tabular-nums">{text.more(hidden)}</span>}
        </div>
      )}
    </section>
  )
}

export { PasskeyList }
