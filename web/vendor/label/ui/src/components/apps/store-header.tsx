import { useId, type ComponentProps, type ReactNode } from "react"
import { useKeepFocus } from "../../lib/keep-focus"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { AppIcon } from "../launcher/app-icon"
import { Progress } from "../meter"
import { Skeleton } from "../skeleton"
import { percentOf, type AppLook } from "./app-state"
import { shortText } from "./store-content"

export type StoreInstallState =
  | { kind: "not-installed" }
  | { kind: "installed" }
  | { kind: "update"; version: string }
  | { kind: "waiting"; reason?: string }
  | { kind: "installing"; progress?: number | null }
  | { kind: "updating"; progress?: number | null }
  | { kind: "failed"; reason: string; installed?: boolean }
  | { kind: "unavailable"; reason: string }

export interface StoreHeaderLabels {
  install: string
  open: string
  update: (version: string) => string
  waiting: string
  installing: string
  updating: string
  retry: string
  cancel: string
}

export const storeHeaderLabels: StoreHeaderLabels = {
  install: "Install",
  open: "Open",
  update: (version) => `Update to ${version}`,
  waiting: "Updates after the task",
  installing: "Installing",
  updating: "Updating",
  retry: "Try again",
  cancel: "Cancel",
}

export interface StoreHeaderProps extends Omit<ComponentProps<"header">, "children" | "color">, AppLook {
  maker?: string
  summary?: string
  meta?: ReactNode
  install: StoreInstallState
  onInstall?: () => void
  onUpdate?: () => void
  onCancel?: () => void
  openHref?: string
  onOpen?: () => void
  labels?: Partial<StoreHeaderLabels>
}

function StoreHeader({
  name: rawName,
  iconSrc,
  color,
  paint,
  maker: rawMaker,
  summary: rawSummary,
  meta,
  install,
  onInstall,
  onUpdate,
  onCancel,
  openHref,
  onOpen,
  labels: labelOverrides,
  className,
  ...props
}: StoreHeaderProps) {
  const labels = { ...storeHeaderLabels, ...labelOverrides }
  const reasonId = useId()
  const focus = useKeepFocus<HTMLDivElement>(install.kind)
  const name = shortText(rawName, 120) ?? ""
  const maker = shortText(rawMaker, 120)
  const summary = shortText(rawSummary, 500)
  const busy = install.kind === "installing" || install.kind === "updating"
  const percent = busy ? percentOf(install.progress) : null
  const busyLabel = install.kind === "updating" ? labels.updating : labels.installing
  const reason = install.kind === "failed" || install.kind === "unavailable" ? install.reason : undefined
  const failedUpdate = install.kind === "failed" && install.installed === true
  const canOpen = failedUpdate || ["installed", "update", "waiting", "updating"].includes(install.kind)
  const retry = failedUpdate ? onUpdate : onInstall
  return (
    <header
      data-slot="store-header"
      data-install={install.kind}
      className={cn("flex min-w-0 flex-wrap items-center gap-x-5 gap-y-4", className)}
      {...props}
    >
      <div className="flex min-w-0 flex-1 basis-72 items-center gap-4.5">
        <AppIcon name={name} src={iconSrc} color={color} paint={paint} size="2xl" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h1
            className="min-w-0 text-2xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
            dir="auto"
          >
            {name}
          </h1>
          {maker && (
            <p className="min-w-0 truncate text-sm font-medium text-primary" dir="auto" title={maker}>
              {maker}
            </p>
          )}
          {summary && (
            <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
              {summary}
            </p>
          )}
          {meta && <div className="flex min-w-0 flex-wrap gap-1.5 pt-1">{meta}</div>}
        </div>
      </div>
      <div
        {...focus}
        data-slot="store-header-actions"
        role="group"
        aria-label={name}
        tabIndex={-1}
        className="flex max-w-full rounded-lg outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring min-w-0 flex-wrap items-center gap-2 *:data-[slot=button]:px-5"
      >
        {(install.kind === "not-installed" || install.kind === "unavailable") && (
          <Button
            size="lg"
            variant="primary"
            disabled={install.kind === "unavailable" || !onInstall}
            aria-describedby={reason ? reasonId : undefined}
            onClick={onInstall}
          >
            {labels.install}
          </Button>
        )}
        {install.kind === "failed" && (
          <Button size="lg" variant="primary" disabled={!retry} aria-describedby={reasonId} onClick={retry}>
            {labels.retry}
          </Button>
        )}
        {install.kind === "update" && (
          <Button size="lg" variant="primary" disabled={!onUpdate} onClick={onUpdate}>
            {labels.update(shortText(install.version, 60) ?? "")}
          </Button>
        )}
        {install.kind === "waiting" && (
          <span aria-live="polite" className="min-w-0 text-sm text-muted-foreground">
            {install.reason ?? labels.waiting}
          </span>
        )}
        {busy && (
          <span className="grid w-40 max-w-full min-w-0 gap-1.5">
            <span className="truncate text-sm font-medium tabular-nums">
              {busyLabel}
              {percent === null ? "" : ` ${percent}%`}
            </span>
            <Progress
              value={percent}
              label={busyLabel}
              valueText={percent === null ? undefined : `${percent}%`}
              className="h-1.5"
            />
          </span>
        )}
        {(busy || install.kind === "waiting") && onCancel && (
          <Button size="lg" variant="ghost" onClick={onCancel}>
            {labels.cancel}
          </Button>
        )}
        {canOpen &&
          (openHref ? (
            <Button asChild size="lg">
              <a href={openHref} onClick={onOpen}>
                {labels.open}
              </a>
            </Button>
          ) : onOpen ? (
            <Button size="lg" onClick={onOpen}>
              {labels.open}
            </Button>
          ) : null)}
      </div>
      {reason && (
        <p
          id={reasonId}
          role={install.kind === "failed" ? "alert" : undefined}
          className={cn(
            "min-w-0 basis-full text-sm [overflow-wrap:anywhere]",
            install.kind === "failed" ? "text-danger" : "text-muted-foreground",
          )}
        >
          {reason}
        </p>
      )}
    </header>
  )
}

function StoreHeaderSkeleton({ className, ...props }: Omit<ComponentProps<"div">, "children">) {
  return (
    <div
      data-slot="store-header-skeleton"
      aria-hidden
      className={cn("flex min-w-0 items-center gap-4.5", className)}
      {...props}
    >
      <Skeleton className="size-20 shrink-0 rounded-widget" />
      <div className="grid min-w-0 flex-1 gap-2">
        <Skeleton className="h-6 w-1/2" />
        <Skeleton className="w-1/3" />
        <Skeleton className="w-2/3" />
      </div>
    </div>
  )
}

export { StoreHeader, StoreHeaderSkeleton }
