import { Check, X } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useKeepFocus } from "../../lib/keep-focus"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { AppIcon } from "../launcher/app-icon"
import { Progress } from "../meter"
import { Panel } from "../panel"
import { AppAccessRow } from "./access-row"
import { percentOf, type AppLook } from "./app-state"
import { shortText } from "./store-content"
import { ReleaseNotes } from "./store-text"

export type AppUpdateStatus =
  | { kind: "available" }
  | { kind: "waiting"; reason?: string }
  | { kind: "downloading"; progress?: number | null }
  | { kind: "installing" }
  | { kind: "failed"; reason: string }
  | { kind: "done" }

export interface AppUpdateActionLabels {
  update: string
  updateApp: (app: string) => string
  waiting: string
  downloading: string
  installing: string
  done: string
  retry: string
  cancel: string
  open: string
  openApp: (app: string) => string
}

export const appUpdateActionLabels: AppUpdateActionLabels = {
  update: "Update",
  updateApp: (app) => `Update ${app}`,
  waiting: "After the task",
  downloading: "Downloading",
  installing: "Installing",
  done: "Updated",
  retry: "Try again",
  cancel: "Cancel",
  open: "Open",
  openApp: (app) => `Open ${app}`,
}

export interface AppUpdateActionProps extends Omit<ComponentProps<"div">, "children"> {
  app: string
  status: AppUpdateStatus
  onUpdate?: () => void
  onCancel?: () => void
  onOpen?: () => void
  disabledReason?: string
  reasonId?: string
  look?: "primary" | "soft"
  labels?: Partial<AppUpdateActionLabels>
}

const softClass = "bg-hover not-disabled:not-aria-disabled:hover:bg-selected"

function AppUpdateAction({
  app,
  status,
  onUpdate,
  onCancel,
  onOpen,
  disabledReason,
  reasonId: shownReasonId,
  look = "primary",
  labels: labelOverrides,
  className,
  ...props
}: AppUpdateActionProps) {
  const labels = { ...appUpdateActionLabels, ...labelOverrides }
  const ownReasonId = useId()
  const reasonId = shownReasonId ?? ownReasonId
  const soft = look === "soft"
  const focus = useKeepFocus<HTMLDivElement>(status.kind)
  const cancel = onCancel && (
    <IconButton size="sm" label={`${labels.cancel}: ${app}`} onClick={onCancel}>
      <X aria-hidden />
    </IconButton>
  )
  const percent = status.kind === "downloading" ? percentOf(status.progress) : null
  return (
    <div
      {...focus}
      data-slot="app-update-action"
      data-status={status.kind}
      role="group"
      aria-label={app}
      tabIndex={-1}
      className={cn(
        "grid rounded-lg outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring max-w-44 min-w-0 shrink-0 justify-items-end gap-1 text-end",
        className,
      )}
      {...props}
    >
      {status.kind === "available" && (
        <>
          <Button
            variant={soft ? "ghost" : "primary"}
            className={soft ? softClass : undefined}
            aria-label={labels.updateApp(app)}
            aria-describedby={disabledReason || shownReasonId ? reasonId : undefined}
            disabled={!onUpdate || Boolean(disabledReason || shownReasonId)}
            onClick={onUpdate}
          >
            {labels.update}
          </Button>
          {disabledReason && !shownReasonId && (
            <p id={reasonId} className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {disabledReason}
            </p>
          )}
        </>
      )}
      {status.kind === "failed" && (
        <>
          <Button
            variant={soft ? "ghost" : "secondary"}
            className={soft ? softClass : undefined}
            aria-label={`${labels.retry}: ${app}`}
            disabled={!onUpdate}
            onClick={onUpdate}
          >
            {labels.retry}
          </Button>
          <p role="alert" className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]">
            {status.reason}
          </p>
        </>
      )}
      {status.kind === "waiting" && (
        <span className="flex min-w-0 items-center gap-1">
          <span aria-live="polite" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {status.reason ?? labels.waiting}
          </span>
          {cancel}
        </span>
      )}
      {(status.kind === "downloading" || status.kind === "installing") && (
        <span className="flex w-36 max-w-full min-w-0 items-center gap-1.5">
          <span className="grid min-w-0 flex-1 gap-1">
            <span className="truncate text-xs text-muted-foreground tabular-nums">
              {status.kind === "installing" ? labels.installing : labels.downloading}
              {percent === null ? "" : ` ${percent}%`}
            </span>
            <Progress
              value={percent}
              label={app}
              valueText={
                status.kind === "installing" ? labels.installing : percent === null ? undefined : `${percent}%`
              }
            />
          </span>
          {status.kind === "downloading" && cancel}
        </span>
      )}
      {status.kind === "done" && onOpen && (
        <Button
          variant={soft ? "ghost" : "secondary"}
          className={soft ? softClass : undefined}
          aria-label={labels.openApp(app)}
          onClick={onOpen}
        >
          {labels.open}
        </Button>
      )}
      {status.kind === "done" && !onOpen && (
        <span aria-live="polite" className="inline-flex min-w-0 items-center gap-1 text-sm font-medium text-ok">
          <Check aria-hidden className="size-4 shrink-0" />
          <span className="min-w-0 truncate">{labels.done}</span>
        </span>
      )}
    </div>
  )
}

interface AppUpdateInfo {
  current?: string
  version: string
  size?: string
  source?: string
  notes?: string | readonly string[]
  status: AppUpdateStatus
  onUpdate?: () => void
  onCancel?: () => void
  disabledReason?: string
  actionLabels?: Partial<AppUpdateActionLabels>
}

const facts = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(" · ")

export interface AppUpdateCardLabels {
  title: (version: string) => string
  current: (version: string) => string
}

export const appUpdateCardLabels: AppUpdateCardLabels = {
  title: (version) => `Version ${version} is out`,
  current: (version) => `You have ${version}`,
}

export interface AppUpdateCardProps extends Omit<ComponentProps<"section">, "title">, AppUpdateInfo {
  app: string
  labels?: Partial<AppUpdateCardLabels>
}

function AppUpdateCard({
  app,
  current,
  version,
  size,
  source,
  notes,
  status,
  onUpdate,
  onCancel,
  disabledReason,
  actionLabels,
  labels: labelOverrides,
  className,
  children,
  ...props
}: AppUpdateCardProps) {
  const labels = { ...appUpdateCardLabels, ...labelOverrides }
  const titleId = useId()
  const shownVersion = shortText(version, 60) ?? ""
  const shownCurrent = shortText(current, 60)
  const line = facts(shownCurrent && labels.current(shownCurrent), shortText(size, 40), source)
  return (
    <Panel
      {...props}
      as="section"
      padding="lg"
      data-slot="app-update-card"
      aria-labelledby={titleId}
      className={cn("gap-3", className)}
    >
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
        <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
          <h2 id={titleId} className="min-w-0 text-title font-semibold [overflow-wrap:anywhere]">
            {labels.title(shownVersion)}
          </h2>
          {line && (
            <p className="min-w-0 text-sm text-muted-foreground tabular-nums [overflow-wrap:anywhere]">{line}</p>
          )}
        </div>
        <AppUpdateAction
          app={app}
          status={status}
          onUpdate={onUpdate}
          onCancel={onCancel}
          disabledReason={disabledReason}
          labels={actionLabels}
        />
      </div>
      {notes !== undefined && <ReleaseNotes content={notes} />}
      {children}
    </Panel>
  )
}

export type AppUpdateListProps = ComponentProps<"ul">

function AppUpdateList({ className, ...props }: AppUpdateListProps) {
  return (
    <ul
      data-slot="app-update-list"
      className={cn(
        "squircle grid min-w-0 divide-y divide-border rounded-xl bg-surface px-4 inset-ring inset-ring-border empty:hidden",
        className,
      )}
      {...props}
    />
  )
}

export interface AppUpdateRowLabels {
  versions: (from: string, to: string) => string
}

export const appUpdateRowLabels: AppUpdateRowLabels = {
  versions: (from, to) => `${from} to ${to}`,
}

export interface AppUpdateRowProps extends Omit<ComponentProps<"li">, "color">, AppLook, AppUpdateInfo {
  href?: string
  maxNotes?: number
  labels?: Partial<AppUpdateRowLabels>
}

function AppUpdateRow({
  name: rawName,
  iconSrc,
  color,
  paint,
  href,
  current,
  version,
  size,
  source,
  notes,
  maxNotes = 5,
  status,
  onUpdate,
  onCancel,
  disabledReason,
  actionLabels,
  labels: labelOverrides,
  className,
  children,
  ...props
}: AppUpdateRowProps) {
  const labels = { ...appUpdateRowLabels, ...labelOverrides }
  const name = shortText(rawName, 120) ?? ""
  const shownVersion = shortText(version, 60) ?? ""
  const shownCurrent = shortText(current, 60)
  const line = facts(
    shownCurrent ? labels.versions(shownCurrent, shownVersion) : shownVersion,
    shortText(size, 40),
    source,
  )
  return (
    <li
      data-slot="app-update-row"
      data-status={status.kind}
      className={cn("flex min-w-0 flex-wrap items-start gap-x-3.5 gap-y-2 py-4", className)}
      {...props}
    >
      <AppIcon name={name} src={iconSrc} color={color} paint={paint} size="lg" />
      <div className="grid min-w-0 flex-1 basis-44 gap-0.5">
        <p className="min-w-0 truncate text-base font-semibold" title={name}>
          {href ? (
            <a
              href={href}
              dir="auto"
              className="rounded-xs underline-offset-2 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            >
              {name}
            </a>
          ) : (
            <bdi>{name}</bdi>
          )}
        </p>
        <p className="min-w-0 text-xs text-muted-foreground tabular-nums [overflow-wrap:anywhere]">{line}</p>
        {notes !== undefined && <ReleaseNotes content={notes} maxItems={maxNotes} size="sm" className="mt-1.5" />}
        {children}
      </div>
      <AppUpdateAction
        app={name}
        status={status}
        onUpdate={onUpdate}
        onCancel={onCancel}
        disabledReason={disabledReason}
        labels={actionLabels}
        className="ms-auto"
      />
    </li>
  )
}

export type AppUpdateMode = "tell" | "auto"

export interface AppUpdatePolicyLabels {
  label: string
  options: Record<AppUpdateMode, string>
  hints: Record<AppUpdateMode, string>
}

export const appUpdatePolicyLabels: AppUpdatePolicyLabels = {
  label: "New versions",
  options: { tell: "Tell me", auto: "Install by themselves" },
  hints: { tell: "You press Update yourself", auto: "In service time, when nobody uses the app" },
}

export interface AppUpdatePolicyProps extends Omit<ComponentProps<"div">, "children" | "onChange" | "onReset"> {
  value: AppUpdateMode | undefined
  onValueChange: (value: AppUpdateMode) => void
  pending?: boolean
  disabledReason?: ReactNode
  error?: ReactNode
  labels?: Partial<AppUpdatePolicyLabels>
}

const modes: readonly AppUpdateMode[] = ["tell", "auto"]

function AppUpdatePolicy({ value, onValueChange, labels: labelOverrides, className, ...props }: AppUpdatePolicyProps) {
  const labels = { ...appUpdatePolicyLabels, ...labelOverrides }
  return (
    <AppAccessRow
      data-slot="app-update-policy"
      label={labels.label}
      value={value}
      options={modes.map((mode) => ({ value: mode, label: labels.options[mode], description: labels.hints[mode] }))}
      onValueChange={(next) => {
        const mode = modes.find((item) => item === next)
        if (mode) onValueChange(mode)
      }}
      className={className}
      {...props}
    />
  )
}

export { AppUpdateAction, AppUpdateCard, AppUpdateList, AppUpdatePolicy, AppUpdateRow }
