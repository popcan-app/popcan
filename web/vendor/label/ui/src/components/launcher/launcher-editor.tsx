import { ArrowDown, ArrowUp, Eye, EyeOff } from "lucide-react"
import { useId, useMemo, useRef, useState, type ComponentProps, type KeyboardEvent } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { Tag } from "../tag"
import { AppIcon } from "./app-icon"
import {
  capSections,
  moveApp,
  positionOf,
  setAppHidden,
  type LauncherApp,
  type LauncherSection,
  type MoveDirection,
} from "./launcher-order"

export interface LauncherEditorLabels {
  moveUp: (name: string) => string
  moveDown: (name: string) => string
  hide: (name: string) => string
  show: (name: string) => string
  hidden: string
  emptySection: string
  instructions: string
  moved: (name: string, position: number, total: number, section: string) => string
  hiddenItems: (count: number) => string
  visibilityChanged: (name: string, hidden: boolean) => string
}

export const defaultLauncherEditorLabels: LauncherEditorLabels = {
  moveUp: (name) => `Move ${name} up`,
  moveDown: (name) => `Move ${name} down`,
  hide: (name) => `Hide ${name}`,
  show: (name) => `Show ${name}`,
  hidden: "Hidden",
  emptySection: "Empty",
  instructions: "Alt and the arrow keys move the focused item.",
  moved: (name, position, total, section) =>
    section ? `${name}: ${position} of ${total} in ${section}` : `${name}: ${position} of ${total}`,
  hiddenItems: (count) => `${count} more not shown`,
  visibilityChanged: (name, hidden) => (hidden ? `${name} hidden` : `${name} shown`),
}

type RowAction = "up" | "down" | "visibility"

const rowActions: readonly RowAction[] = ["up", "down", "visibility"]

function actionOf(target: EventTarget, fallback: RowAction): RowAction {
  const action = target instanceof HTMLElement ? target.dataset.action : undefined
  return rowActions.find((candidate) => candidate === action) ?? fallback
}

const rowSelector = '[data-slot="launcher-editor-item"]'

function focusRow(row: Element | null | undefined, action: string | undefined) {
  if (!row) return
  const preferred = action ? row.querySelector<HTMLElement>(`[data-action="${action}"]:not(:disabled)`) : null
  const target = preferred ?? row.querySelector<HTMLElement>("[data-action]:not(:disabled)")
  target?.focus()
}

function moveRowFocus(event: KeyboardEvent<HTMLElement>) {
  if (event.altKey || (event.key !== "ArrowUp" && event.key !== "ArrowDown")) return
  const active = document.activeElement
  if (!(active instanceof HTMLElement)) return
  const row = active.closest(rowSelector)
  if (!row) return
  const rows = [...event.currentTarget.querySelectorAll(rowSelector)]
  const index = rows.indexOf(row)
  const next = rows[event.key === "ArrowUp" ? index - 1 : index + 1]
  if (!next) return
  event.preventDefault()
  focusRow(next, active.dataset.action)
}

interface RowProps {
  app: LauncherApp
  canUp: boolean
  canDown: boolean
  disabled: boolean
  labels: LauncherEditorLabels
  onMove: (app: LauncherApp, direction: MoveDirection, action: RowAction) => void
  onHidden: (app: LauncherApp, hidden: boolean) => void
  rowRef: (node: HTMLLIElement | null) => void
}

function EditorRow({ app, canUp, canDown, disabled, labels, onMove, onHidden, rowRef }: RowProps) {
  const hidden = Boolean(app.hidden)
  return (
    <li
      ref={rowRef}
      data-slot="launcher-editor-item"
      data-hidden={hidden || undefined}
      className="flex min-h-9 min-w-0 items-center gap-2.5 rounded-lg px-2 py-1 not-has-disabled:hover:bg-hover"
      onKeyDown={(event) => {
        if (!event.altKey || disabled) return
        if (event.key === "ArrowUp" && canUp) {
          event.preventDefault()
          onMove(app, "up", actionOf(event.target, "up"))
        } else if (event.key === "ArrowDown" && canDown) {
          event.preventDefault()
          onMove(app, "down", actionOf(event.target, "down"))
        }
      }}
    >
      <AppIcon name={app.name} src={app.src} color={app.color} size="md" className={cn(hidden && "opacity-45")} />
      <span
        className={cn("min-w-0 flex-1 truncate text-sm", hidden && "text-muted-foreground")}
        dir="auto"
        title={app.name}
      >
        {app.name}
      </span>
      {hidden && (
        <Tag size="sm" data-slot="launcher-editor-hidden">
          {labels.hidden}
        </Tag>
      )}
      <span className="flex shrink-0 items-center gap-0.5">
        <IconButton
          label={labels.moveUp(app.name)}
          size="sm"
          data-action="up"
          disabled={disabled || !canUp}
          onClick={() => onMove(app, "up", "up")}
        >
          <ArrowUp aria-hidden />
        </IconButton>
        <IconButton
          label={labels.moveDown(app.name)}
          size="sm"
          data-action="down"
          disabled={disabled || !canDown}
          onClick={() => onMove(app, "down", "down")}
        >
          <ArrowDown aria-hidden />
        </IconButton>
        <IconButton
          label={hidden ? labels.show(app.name) : labels.hide(app.name)}
          size="sm"
          data-action="visibility"
          disabled={disabled}
          onClick={() => onHidden(app, !hidden)}
        >
          {hidden ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
        </IconButton>
      </span>
    </li>
  )
}

export interface LauncherEditorProps extends Omit<ComponentProps<"div">, "onChange" | "children"> {
  label: string
  value: readonly LauncherSection[]
  onChange: (next: readonly LauncherSection[]) => void
  disabled?: boolean
  maxItems?: number
  labels?: Partial<LauncherEditorLabels>
}

function LauncherEditor({
  label,
  value,
  onChange,
  disabled = false,
  maxItems = 500,
  labels: labelOverrides,
  className,
  onKeyDown,
  ...props
}: LauncherEditorProps) {
  const base = useId()
  const labels = useMemo(() => ({ ...defaultLauncherEditorLabels, ...labelOverrides }), [labelOverrides])
  const [announcement, setAnnouncement] = useState("")
  const pendingFocus = useRef<{ id: string; action: RowAction } | null>(null)
  const capped = capSections(value, maxItems)

  const move = (app: LauncherApp, direction: MoveDirection, action: RowAction) => {
    const next = moveApp(value, app.id, direction)
    if (next === value) return
    pendingFocus.current = { id: app.id, action }
    const at = positionOf(next, app.id)
    if (at) setAnnouncement(labels.moved(app.name, at.position, at.total, at.section.title ?? ""))
    onChange(next)
  }

  const setHidden = (app: LauncherApp, hidden: boolean) => {
    const next = setAppHidden(value, app.id, hidden)
    if (next === value) return
    pendingFocus.current = { id: app.id, action: "visibility" }
    setAnnouncement(labels.visibilityChanged(app.name, hidden))
    onChange(next)
  }

  const rowRef = (id: string) => (node: HTMLLIElement | null) => {
    const pending = pendingFocus.current
    if (!node || !pending || pending.id !== id) return
    pendingFocus.current = null
    focusRow(node, pending.action)
  }

  return (
    <div
      data-slot="launcher-editor"
      role="group"
      aria-label={label}
      aria-describedby={`${base}-instructions`}
      className={cn("grid min-w-0 gap-3", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveRowFocus(event)
      }}
      {...props}
    >
      <p id={`${base}-instructions`} className="sr-only">
        {labels.instructions}
      </p>
      {capped.sections.map((section, index) => {
        const titleId = `${base}-section-${index}`
        return (
          <section
            key={section.id}
            data-slot="launcher-editor-section"
            aria-labelledby={section.title ? titleId : undefined}
            className="grid min-w-0 gap-1"
          >
            {section.title && (
              <h2
                id={titleId}
                className="min-w-0 truncate px-2 text-xs font-semibold text-muted-foreground"
                dir="auto"
                title={section.title}
              >
                {section.title}
              </h2>
            )}
            {section.apps.length === 0 && value[index]?.apps.length === 0 ? (
              <p className="min-h-9 rounded-md px-2 py-2 text-sm text-muted-foreground inset-ring inset-ring-border">
                {labels.emptySection}
              </p>
            ) : (
              <ul className="grid min-w-0 gap-px">
                {section.apps.map((app, appIndex) => (
                  <EditorRow
                    key={app.id}
                    app={app}
                    canUp={index > 0 || appIndex > 0}
                    canDown={index < value.length - 1 || appIndex < (value[index]?.apps.length ?? 0) - 1}
                    disabled={disabled}
                    labels={labels}
                    onMove={move}
                    onHidden={setHidden}
                    rowRef={rowRef(app.id)}
                  />
                ))}
              </ul>
            )}
          </section>
        )
      })}
      {capped.hidden > 0 && (
        <p data-slot="launcher-editor-more" className="px-2 text-xs text-muted-foreground tabular-nums">
          {labels.hiddenItems(capped.hidden)}
        </p>
      )}
      <p aria-live="polite" className="sr-only">
        {announcement}
      </p>
    </div>
  )
}

export { LauncherEditor }
