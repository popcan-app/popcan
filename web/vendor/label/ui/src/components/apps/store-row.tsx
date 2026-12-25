import { useId, type ComponentProps, type MouseEventHandler, type ReactNode } from "react"
import { pressTarget } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { AppIcon } from "../launcher/app-icon"
import { MoreMenu, type MoreMenuItem } from "../more-menu"
import type { AppLook } from "./app-state"
import { AppUpdateAction, type AppUpdateActionLabels, type AppUpdateStatus } from "./app-update"
import { shortText } from "./store-content"

export interface StoreRowListProps extends ComponentProps<"ul"> {
  columns?: 1 | 2
}

function StoreRowList({ columns = 1, className, ...props }: StoreRowListProps) {
  return (
    <ul
      data-slot="store-row-list"
      data-columns={columns}
      className={cn(
        "grid min-w-0 gap-x-9 empty:hidden",
        columns === 2 && "grid-cols-[repeat(auto-fill,minmax(min(100%,max(20rem,40%)),1fr))]",
        className,
      )}
      {...props}
    />
  )
}

type OpenTarget =
  | { href: string; onClick?: MouseEventHandler<HTMLAnchorElement> }
  | { href?: undefined; onClick?: MouseEventHandler<HTMLButtonElement> }

interface RowProps extends AppLook {
  slot: string
  state: string
  target: OpenTarget
  line?: string
  facts?: string
  reason?: string
  reasonId: string
  children: ReactNode
  className?: string
  rest: Omit<ComponentProps<"li">, "children" | "className" | "color" | "onClick">
}

function Row({
  slot,
  state,
  name,
  iconSrc,
  color,
  paint,
  target,
  line,
  facts,
  reason,
  reasonId,
  children,
  className,
  rest,
}: RowProps) {
  const textClass = "grid w-full min-w-0 justify-items-start leading-snug text-start"
  const text = (
    <>
      <span className="max-w-full truncate text-sm font-medium" dir="auto" title={name}>
        {name}
      </span>
      {line && (
        <span className="max-w-full truncate text-sm text-muted-foreground" dir="auto" title={line}>
          {line}
        </span>
      )}
      {facts && (
        <span className="max-w-full truncate text-xs text-muted-foreground tabular-nums" dir="auto" title={facts}>
          {facts}
        </span>
      )}
    </>
  )
  const pressable = target.href !== undefined || target.onClick !== undefined
  return (
    <li data-slot={slot} data-state={state} className={cn("flex min-w-0 gap-3 pt-3", className)} {...rest}>
      <AppIcon name={name} src={iconSrc} color={color} paint={paint} size="lg" />
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-2 border-b border-border pb-3">
        <div className="grid min-w-0 flex-1 basis-36 gap-0.5">
          {pressable ? (
            pressTarget({
              ...target,
              "data-slot": `${slot}-open`,
              className: cn(
                textClass,
                "rounded-xs outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
              ),
              children: text,
            })
          ) : (
            <div className={textClass}>{text}</div>
          )}
          {reason && (
            <p
              id={reasonId}
              data-slot="store-row-reason"
              className="min-w-0 text-xs text-warn [overflow-wrap:anywhere]"
            >
              {reason}
            </p>
          )}
        </div>
        <div className="ms-auto flex max-w-full min-w-0 items-center gap-1">{children}</div>
      </div>
    </li>
  )
}

const joined = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(" · ") || undefined

export type StoreRowStatus =
  | { kind: "available" }
  | { kind: "installed" }
  | { kind: "update" }
  | { kind: "blocked"; reason: string }
  | { kind: "failed"; reason: string; update?: boolean }
  | Extract<AppUpdateStatus, { kind: "waiting" | "downloading" | "installing" }>

export interface StoreRowLabels {
  install: string
  installApp: (app: string) => string
  installed: string
}

export const storeRowLabels: StoreRowLabels = {
  install: "Install",
  installApp: (app) => `Install ${app}`,
  installed: "Installed",
}

export type StoreRowProps = AppLook &
  OpenTarget &
  Omit<ComponentProps<"li">, "children" | "color" | "onClick"> & {
    maker?: string
    line?: string
    facts?: readonly string[]
    status: StoreRowStatus
    onInstall?: () => void
    onUpdate?: () => void
    onCancel?: () => void
    onOpenApp?: () => void
    labels?: Partial<StoreRowLabels>
    actionLabels?: Partial<AppUpdateActionLabels>
  }

function actionStatus(status: StoreRowStatus): AppUpdateStatus {
  if (status.kind === "installed") return { kind: "done" }
  if (status.kind === "update" || status.kind === "blocked") return { kind: "available" }
  if (status.kind === "failed") return { kind: "failed", reason: status.reason }
  return status
}

function StoreRow({
  name: rawName,
  iconSrc,
  color,
  paint,
  href,
  onClick,
  maker,
  line,
  facts,
  status,
  onInstall,
  onUpdate,
  onCancel,
  onOpenApp,
  labels: labelOverrides,
  actionLabels,
  className,
  ...rest
}: StoreRowProps) {
  const labels = { ...storeRowLabels, ...labelOverrides }
  const reasonId = useId()
  const name = shortText(rawName, 120) ?? ""
  const blocked = status.kind === "blocked"
  const updates = status.kind === "update" || (status.kind === "failed" && status.update === true)
  const installs = status.kind === "available" || blocked
  const target = (href === undefined ? { onClick } : { href, onClick }) as OpenTarget
  return (
    <Row
      slot="store-row"
      state={status.kind}
      name={name}
      iconSrc={iconSrc}
      color={color}
      paint={paint}
      target={target}
      line={shortText(line, 160)}
      facts={joined(
        shortText(maker, 80),
        status.kind === "installed" ? labels.installed : undefined,
        ...(facts ?? []).map((fact) => shortText(fact, 60)),
      )}
      reason={status.kind === "blocked" ? status.reason : undefined}
      reasonId={reasonId}
      className={className}
      rest={rest}
    >
      {(status.kind !== "installed" || onOpenApp) && (
        <AppUpdateAction
          app={name}
          look="soft"
          status={actionStatus(status)}
          onUpdate={updates ? onUpdate : (onInstall ?? onUpdate)}
          onCancel={onCancel}
          onOpen={onOpenApp}
          reasonId={blocked ? reasonId : undefined}
          labels={installs ? { ...actionLabels, update: labels.install, updateApp: labels.installApp } : actionLabels}
        />
      )}
    </Row>
  )
}

export interface InstalledAppRowLabels {
  version: (version: string) => string
  versions: (from: string, to: string) => string
  upToDate: string
  more: (app: string) => string
}

export const installedAppRowLabels: InstalledAppRowLabels = {
  version: (version) => `Version ${version}`,
  versions: (from, to) => `Version ${from} to ${to}`,
  upToDate: "Up to date",
  more: (app) => `More for ${app}`,
}

export type InstalledAppRowProps = AppLook &
  OpenTarget &
  Omit<ComponentProps<"li">, "children" | "color" | "onClick"> & {
    version: string
    nextVersion?: string
    news?: string
    facts?: readonly string[]
    status?: AppUpdateStatus
    onUpdate?: () => void
    onCancel?: () => void
    disabledReason?: string
    menu?: readonly MoreMenuItem[]
    labels?: Partial<InstalledAppRowLabels>
    actionLabels?: Partial<AppUpdateActionLabels>
  }

function InstalledAppRow({
  name: rawName,
  iconSrc,
  color,
  paint,
  href,
  onClick,
  version: rawVersion,
  nextVersion,
  news,
  facts,
  status,
  onUpdate,
  onCancel,
  disabledReason,
  menu,
  labels: labelOverrides,
  actionLabels,
  className,
  ...rest
}: InstalledAppRowProps) {
  const labels = { ...installedAppRowLabels, ...labelOverrides }
  const reasonId = useId()
  const name = shortText(rawName, 120) ?? ""
  const version = shortText(rawVersion, 60) ?? ""
  const next = status && status.kind !== "done" ? shortText(nextVersion, 60) : undefined
  const versions = next ? labels.versions(version, next) : labels.version(version)
  const line = status && status.kind !== "done" ? shortText(news, 160) : undefined
  const blocked = status?.kind === "available" && disabledReason !== undefined
  const target = (href === undefined ? { onClick } : { href, onClick }) as OpenTarget
  return (
    <Row
      slot="installed-app-row"
      state={status?.kind ?? "current"}
      name={name}
      iconSrc={iconSrc}
      color={color}
      paint={paint}
      target={target}
      line={line}
      facts={joined(versions, ...(facts ?? []).map((fact) => shortText(fact, 60)))}
      reason={blocked ? disabledReason : undefined}
      reasonId={reasonId}
      className={className}
      rest={rest}
    >
      {status ? (
        <AppUpdateAction
          app={name}
          look="soft"
          status={status}
          onUpdate={onUpdate}
          onCancel={onCancel}
          reasonId={blocked ? reasonId : undefined}
          labels={actionLabels}
        />
      ) : (
        <span className="min-w-0 truncate px-2 text-xs text-muted-foreground">{labels.upToDate}</span>
      )}
      {menu && menu.length > 0 && <MoreMenu label={labels.more(name)} items={menu} />}
    </Row>
  )
}

export { InstalledAppRow, StoreRow, StoreRowList }
