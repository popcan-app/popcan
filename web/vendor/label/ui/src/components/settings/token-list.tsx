import { ChevronLeft, ChevronRight, KeyRound, Plug, TriangleAlert } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { pageInfo } from "../data-display/table"
import { Empty } from "../empty"
import { InlineConfirm } from "../inline-confirm"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import { capabilitiesOf, formatAgo, formatExpiry, isExpired, type CapabilityDef, type RelativeText } from "./settings"
import { SettingsIcon } from "./settings-layout"

const keyIcon = <KeyRound />

export interface TokenItem {
  id: string
  name: string
  hint?: string
  kind?: string
  capabilities: readonly string[]
  scope?: string
  lastUsedAt?: number | null
  expiresAt?: number | null
  revokeDisabledReason?: string
}

export interface TokenListPaging {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
}

export interface TokenListText {
  revoke: string
  revokeQuestion: (name: string) => string
  cancel: string
  risky: string
  morePills: (count: number) => string
  neverUsed: string
  lastUsed: (ago: string) => string
  range: (from: number, to: number, total: number) => string
  previous: string
  next: string
  pages: string
  emptyTitle: string
  emptyDescription: string
  loading: string
  client: string
  can: string
  devices: string
  lastUsedColumn: string
  actions: string
  allDevices: string
  nothing: string
  label: string
  relativeText: RelativeText
}

export const tokenListLabels: TokenListText = {
  revoke: "Revoke",
  revokeQuestion: (name) => `Revoke ${name}? It stops working at once.`,
  cancel: "Cancel",
  risky: "risky",
  morePills: (count) => `+${count} more`,
  neverUsed: "Never used",
  lastUsed: (ago) => `Last used ${ago.toLowerCase()}`,
  range: (from, to, total) => `${from}–${to} of ${total}`,
  previous: "Previous page",
  next: "Next page",
  pages: "Token pages",
  emptyTitle: "No tokens yet",
  emptyDescription: "Create a token to let a script or client reach your devices.",
  loading: "Loading tokens",
  client: "Client",
  can: "Can",
  devices: "Devices",
  lastUsedColumn: "Last used",
  actions: "Actions",
  allDevices: "All",
  nothing: "Nothing",
  label: "Tokens",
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

export type TokenListLayout = "list" | "table"

export interface TokenListProps extends Omit<ComponentProps<"section">, "title"> {
  headingAs?: "h2" | "h3" | "h4"
  tokens: readonly TokenItem[]
  capabilities: readonly CapabilityDef[]
  now: number
  label?: string
  title?: ReactNode
  action?: ReactNode
  layout?: TokenListLayout
  paging?: TokenListPaging
  onRevoke?: (id: string) => void
  revokingId?: string | null
  loading?: boolean
  error?: ReactNode
  onRetry?: () => void
  emptyAction?: ReactNode
  maxPills?: number
  maxItems?: number
  text?: Partial<TokenListText>
  relativeText?: Partial<RelativeText>
}

interface CapabilityPillsProps {
  ids: readonly string[]
  catalog: readonly CapabilityDef[]
  max: number
  text: TokenListText
}

function CapabilityPills({ ids, catalog, max, text }: CapabilityPillsProps) {
  const all = capabilitiesOf(ids, catalog)
  const ordered = [...all.filter((capability) => capability.risky), ...all.filter((capability) => !capability.risky)]
  const shown = ordered.slice(0, Math.max(0, max))
  const rest = ordered.length - shown.length
  if (ordered.length === 0) return null
  return (
    <span data-slot="token-list-capabilities" className="inline min-w-0">
      {shown.map((capability, index) => (
        <span key={capability.id}>
          {index > 0 && <span aria-hidden> · </span>}
          {capability.risky ? (
            <span data-risky="true" className="font-medium text-warn" title={`${capability.label} · ${text.risky}`}>
              <TriangleAlert aria-hidden className="me-0.5 inline size-3 align-[-0.125em]" />
              <span dir="auto">{capability.label}</span>
              <span className="sr-only"> · {text.risky}</span>
            </span>
          ) : (
            <span dir="auto">{capability.label}</span>
          )}
        </span>
      ))}
      {rest > 0 && <span className="tabular-nums"> · {text.morePills(rest)}</span>}
    </span>
  )
}

function TokenList({
  tokens,
  capabilities,
  now,
  label: labelProp,
  title,
  action,
  layout = "list",
  paging,
  onRevoke,
  revokingId = null,
  loading = false,
  error,
  onRetry,
  emptyAction,
  maxPills = 4,
  maxItems = 100,
  text: overrides,
  relativeText,
  headingAs: Heading = "h3",
  className,
  ...props
}: TokenListProps) {
  const text = { ...tokenListLabels, ...overrides }
  const relative = { ...text.relativeText, ...relativeText }
  const label = labelProp ?? text.label
  const info = paging ? pageInfo(paging.page, paging.pageSize, paging.total) : null
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 0))
  const rows = tokens.slice(0, info ? Math.min(cap, Math.max(1, Math.floor(paging?.pageSize ?? cap))) : cap)
  const titleId = useId()
  const hasHeader = Boolean(title) || Boolean(action)
  const skeletons = Array.from({ length: Math.min(5, Math.max(1, paging?.pageSize ?? 3)) }, (_, index) => index)

  let body: ReactNode
  if (error) {
    body = <LoadError className="py-6" description={error} onRetry={onRetry} />
  } else if (loading) {
    body = (
      <div data-slot="token-list-loading" role="status" aria-label={text.loading} className="grid gap-px">
        {skeletons.map((index) => (
          <div key={index} className="flex min-h-13 items-center gap-2.5 px-3 py-2">
            <Skeleton className="size-7.5 rounded-lg" />
            <div className="grid flex-1 gap-1.5">
              <Skeleton className="w-32" />
              <Skeleton className="h-3 w-48" />
            </div>
          </div>
        ))}
      </div>
    )
  } else if (rows.length === 0) {
    body = (
      <Empty
        icon={keyIcon}
        title={text.emptyTitle}
        description={text.emptyDescription}
        action={emptyAction}
        className="py-6"
      />
    )
  } else if (layout === "table") {
    body = (
      <div data-slot="token-list-table" className="min-w-0 overflow-x-auto">
        <table className="w-full border-collapse text-start tabular-nums">
          <thead>
            <tr>
              {[text.client, text.can, text.devices, text.lastUsedColumn].map((heading) => (
                <th
                  key={heading}
                  scope="col"
                  className="h-7.5 border-b border-border bg-surface px-2.5 text-start text-label font-semibold whitespace-nowrap text-muted-foreground"
                >
                  {heading}
                </th>
              ))}
              {onRevoke && (
                <th scope="col" className="h-7.5 border-b border-border bg-surface px-2.5">
                  <span className="sr-only">{text.actions}</span>
                </th>
              )}
            </tr>
          </thead>
          <tbody>
            {rows.map((token) => {
              const expired = isExpired(token.expiresAt, now)
              const granted = capabilitiesOf(token.capabilities, capabilities)
              const risky = granted.some((capability) => capability.risky)
              const can = granted.map((capability) => capability.label).join(", ")
              const cell = "h-8 border-b border-border px-2.5 align-middle group-last:border-b-0"
              return (
                <tr
                  key={token.id}
                  data-slot="token-list-item"
                  data-expired={expired || undefined}
                  className="group hover:bg-hover"
                >
                  <td className={cell}>
                    <span className="flex max-w-70 min-w-0 items-center gap-1.5">
                      <span
                        className={cn("min-w-0 truncate font-medium", expired && "text-muted-foreground")}
                        dir="auto"
                        title={token.hint ? `${token.name} · ${token.hint}` : token.name}
                      >
                        {token.name}
                        {token.kind && <span className="sr-only"> · {token.kind}</span>}
                      </span>
                      {expired && (
                        <Tag tone="danger" size="sm">
                          {formatExpiry(token.expiresAt, now, relative)}
                        </Tag>
                      )}
                    </span>
                  </td>
                  <td className={cell}>
                    {can ? (
                      <Tag
                        data-slot="token-list-capabilities"
                        data-risky={risky || undefined}
                        tone={risky ? "warn" : "neutral"}
                        className="max-w-60"
                        title={risky ? `${can} · ${text.risky}` : can}
                      >
                        {risky && <TriangleAlert aria-hidden />}
                        <span className="min-w-0 truncate" dir="auto">
                          {can}
                        </span>
                        {risky && <span className="sr-only"> · {text.risky}</span>}
                      </Tag>
                    ) : (
                      <span className="text-muted-foreground">{text.nothing}</span>
                    )}
                  </td>
                  <td className={cell}>
                    <span className="block max-w-50 min-w-0 truncate" dir="auto" title={token.scope ?? text.allDevices}>
                      {token.scope ?? text.allDevices}
                    </span>
                  </td>
                  <td className={cn(cell, "whitespace-nowrap text-muted-foreground")}>
                    {formatAgo(token.lastUsedAt, now, { ...relative, never: text.neverUsed })}
                  </td>
                  {onRevoke && (
                    <td className={cn(cell, "text-end")}>
                      <InlineConfirm
                        label={text.revoke}
                        question={text.revokeQuestion(token.name)}
                        confirmLabel={text.revoke}
                        cancelLabel={text.cancel}
                        confirming={revokingId === token.id}
                        disabled={Boolean(token.revokeDisabledReason)}
                        onConfirm={() => onRevoke(token.id)}
                      />
                      {token.revokeDisabledReason && (
                        <p
                          data-slot="token-list-revoke-reason"
                          className="ms-auto max-w-56 min-w-0 pb-1 text-end text-2xs whitespace-normal text-muted-foreground [overflow-wrap:anywhere]"
                        >
                          {token.revokeDisabledReason}
                        </p>
                      )}
                    </td>
                  )}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    )
  } else {
    body = (
      <ul data-slot="token-list-items" className="grid min-w-0 divide-y divide-border">
        {rows.map((token) => {
          const expired = isExpired(token.expiresAt, now)
          const lastUsed =
            token.lastUsedAt === null || token.lastUsedAt === undefined
              ? text.neverUsed
              : text.lastUsed(formatAgo(token.lastUsedAt, now, relative))
          return (
            <li
              key={token.id}
              data-slot="token-list-item"
              data-expired={expired || undefined}
              className="flex min-h-13 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2 px-3 py-2"
            >
              <SettingsIcon tone={token.kind ? "primary" : "agent"}>
                {token.kind ? <Plug /> : <KeyRound />}
              </SettingsIcon>
              <div className="grid min-w-0 flex-1 basis-48 gap-px leading-snug">
                <span className="min-w-0 truncate text-sm font-medium" dir="auto" title={token.name}>
                  {token.name}
                  {token.kind && <span className="sr-only"> · {token.kind}</span>}
                </span>
                <p className="min-w-0 text-xs text-muted-foreground tabular-nums [overflow-wrap:anywhere]">
                  {token.hint && (
                    <>
                      <code className="font-mono" title={token.hint}>
                        {token.hint}
                      </code>
                      <span aria-hidden> · </span>
                    </>
                  )}
                  {capabilitiesOf(token.capabilities, capabilities).length > 0 && (
                    <>
                      <CapabilityPills ids={token.capabilities} catalog={capabilities} max={maxPills} text={text} />
                      <span aria-hidden> · </span>
                    </>
                  )}
                  {token.scope && (
                    <>
                      <span dir="auto">{token.scope}</span>
                      <span aria-hidden> · </span>
                    </>
                  )}
                  <span>{lastUsed}</span>
                  <span aria-hidden> · </span>
                  <span className={cn(expired && "font-medium text-danger")}>
                    {formatExpiry(token.expiresAt, now, relative)}
                  </span>
                </p>
              </div>
              {onRevoke && (
                <div className="ms-auto flex max-w-full min-w-0 flex-col items-end gap-1">
                  <InlineConfirm
                    label={text.revoke}
                    question={text.revokeQuestion(token.name)}
                    confirmLabel={text.revoke}
                    cancelLabel={text.cancel}
                    confirming={revokingId === token.id}
                    disabled={Boolean(token.revokeDisabledReason)}
                    onConfirm={() => onRevoke(token.id)}
                  />
                  {token.revokeDisabledReason && (
                    <p
                      data-slot="token-list-revoke-reason"
                      className="max-w-56 min-w-0 text-end text-xs text-muted-foreground [overflow-wrap:anywhere]"
                    >
                      {token.revokeDisabledReason}
                    </p>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ul>
    )
  }

  const card = (
    <>
      {body}
      {info && paging && !error && !loading && info.total > 0 && (
        <nav
          data-slot="token-list-pager"
          aria-label={text.pages}
          className="flex min-h-10 min-w-0 flex-wrap items-center justify-end gap-2 border-t border-border px-3 py-1.5"
        >
          <span className="min-w-0 text-xs text-muted-foreground tabular-nums" aria-live="polite">
            {text.range(info.from, info.to, info.total)}
          </span>
          <IconButton
            size="sm"
            label={text.previous}
            disabled={!info.hasPrevious}
            onClick={() => paging.onPageChange(info.page - 1)}
          >
            <ChevronLeft aria-hidden className="rtl:rotate-180" />
          </IconButton>
          <IconButton
            size="sm"
            label={text.next}
            disabled={!info.hasNext}
            onClick={() => paging.onPageChange(info.page + 1)}
          >
            <ChevronRight aria-hidden className="rtl:rotate-180" />
          </IconButton>
        </nav>
      )}
    </>
  )

  if (!hasHeader) {
    return (
      <section
        role="group"
        data-slot="token-list"
        aria-label={label}
        data-layout={layout}
        aria-busy={loading || undefined}
        className={cn("grid min-w-0 overflow-hidden rounded-lg-plus border border-border bg-surface", className)}
        {...props}
      >
        {card}
      </section>
    )
  }

  return (
    <section
      role="group"
      data-slot="token-list"
      data-layout={layout}
      aria-label={title ? undefined : label}
      aria-labelledby={title ? titleId : undefined}
      aria-busy={loading || undefined}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <div data-slot="token-list-header" className="flex min-w-0 flex-wrap items-center gap-2">
        {title && (
          <Heading id={titleId} className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">
            {title}
          </Heading>
        )}
        {action && <div className="ms-auto flex max-w-full min-w-0 flex-wrap items-center gap-1.5">{action}</div>}
      </div>
      <div
        data-slot="token-list-card"
        className="grid min-w-0 overflow-hidden rounded-xl border border-border bg-surface"
      >
        {card}
      </div>
    </section>
  )
}

export { TokenList }
