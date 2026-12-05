import { ArrowDown, ArrowRight, ArrowUp, Ellipsis, Pencil, Plus, Trash2, TriangleExclamationPoint } from "lucide-react"
import { Fragment, useEffect, useId, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { DropdownMenuItem } from "../dropdown-menu"
import { Empty } from "../empty"
import { MoreMenu } from "../more-menu"
import { Switch } from "../switch"
import { ExitPicker } from "./exit-picker"
import { RuleChip } from "./rule-chip"
import { moveItem, replaceRule, type RouteExit, type RoutingRule } from "./routing"

export interface RoutingRuleEditorLabels {
  list: string
  title: string
  hint: string
  add: string
  and: string
  everythingElse: string
  sendTo: string
  enabled: (index: number) => string
  moveUp: (index: number) => string
  moveDown: (index: number) => string
  menu: (index: number) => string
  edit: string
  remove: string
  emptyTitle: string
  emptyDescription: string
  moved: (position: number) => string
  removed: string
  more: (count: number) => string
}

export const defaultRoutingRuleEditorLabels: RoutingRuleEditorLabels = {
  list: "Routing rules",
  title: "Rules",
  hint: "The first rule that matches decides",
  add: "Add a rule",
  and: "and",
  everythingElse: "Everything else",
  sendTo: "Send to",
  enabled: (index) => `Rule ${index}`,
  moveUp: (index) => `Move rule ${index} up`,
  moveDown: (index) => `Move rule ${index} down`,
  menu: (index) => `Rule ${index} menu`,
  edit: "Edit",
  remove: "Delete",
  emptyTitle: "No rules yet",
  emptyDescription: "Everything goes the way the last row says",
  moved: (position) => `Moved to position ${position}`,
  removed: "Rule deleted",
  more: (count) => (count === 1 ? "1 more rule not shown" : `${count} more rules not shown`),
}

export interface RoutingRuleEditorProps extends Omit<ComponentProps<"section">, "children"> {
  rules: readonly RoutingRule[]
  exits: readonly RouteExit[]
  defaultExitId: string
  onRulesChange: (rules: RoutingRule[]) => void
  onDefaultExitChange: (id: string) => void
  onAdd?: () => void
  onEdit?: (id: string) => void
  errors?: Readonly<Record<string, string>>
  error?: ReactNode
  limit?: number
  disabled?: boolean
  labels?: Partial<RoutingRuleEditorLabels>
}

const indexBadge =
  "grid size-5.5 shrink-0 place-items-center rounded-md bg-surface-2 text-2xs font-semibold text-muted-foreground tabular-nums [&_svg]:size-3.5"

const arrow = <ArrowRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground rtl:rotate-180" />

interface RowProps {
  rule: RoutingRule
  index: number
  count: number
  exits: readonly RouteExit[]
  labels: RoutingRuleEditorLabels
  error?: string
  disabled: boolean
  onChange: (rule: RoutingRule) => void
  onMove: (delta: number) => void
  onRemove: () => void
  onEdit?: () => void
}

function RuleRow({ rule, index, count, exits, labels, error, disabled, onChange, onMove, onRemove, onEdit }: RowProps) {
  const n = index + 1
  const errorId = useId()
  const describedBy = error ? errorId : undefined
  return (
    <li
      data-slot="routing-rule"
      data-rule-id={rule.id}
      data-state={rule.enabled ? "on" : "off"}
      data-invalid={error ? true : undefined}
      className="group/rule flex min-h-13 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2 py-2 ps-3 pe-2.5 data-invalid:bg-danger/5"
    >
      <span aria-hidden className={indexBadge}>
        {n}
      </span>
      <div className="flex min-w-0 flex-1 basis-60 flex-wrap items-center gap-x-1.5 gap-y-1 group-data-[state=off]/rule:opacity-50">
        {rule.conditions.map((condition, k) => (
          <Fragment key={condition.id}>
            {k > 0 && <span className="text-2xs text-muted-foreground">{labels.and}</span>}
            <RuleChip icon={condition.icon} label={condition.label} value={condition.value} />
          </Fragment>
        ))}
        {rule.note && (
          <span className="min-w-0 basis-full text-label text-muted-foreground" dir="auto">
            {rule.note}
          </span>
        )}
        {error && (
          <span
            id={errorId}
            data-slot="routing-rule-error"
            className="flex min-w-0 basis-full items-center gap-1 text-label text-danger [overflow-wrap:anywhere] [&_svg]:size-3.5 [&_svg]:shrink-0"
            dir="auto"
          >
            <TriangleExclamationPoint aria-hidden />
            {error}
          </span>
        )}
      </div>
      <span className="flex max-w-full min-w-0 shrink-0 items-center gap-1.5 group-data-[state=off]/rule:opacity-50">
        {arrow}
        <ExitPicker
          label={`${labels.enabled(n)} · ${labels.sendTo}`}
          exits={exits}
          value={rule.exitId}
          disabled={disabled}
          onValueChange={(exitId) => onChange({ ...rule, exitId })}
          aria-describedby={describedBy}
        />
      </span>
      {rule.hits && (
        <span className="shrink-0 text-2xs whitespace-nowrap text-muted-foreground tabular-nums">{rule.hits}</span>
      )}
      <span className="flex shrink-0 items-center gap-0.5">
        <IconButton
          size="sm"
          data-action="up"
          label={labels.moveUp(n)}
          disabled={disabled || index === 0}
          onClick={() => onMove(-1)}
        >
          <ArrowUp aria-hidden />
        </IconButton>
        <IconButton
          size="sm"
          data-action="down"
          label={labels.moveDown(n)}
          disabled={disabled || index === count - 1}
          onClick={() => onMove(1)}
        >
          <ArrowDown aria-hidden />
        </IconButton>
      </span>
      <Switch
        aria-label={labels.enabled(n)}
        aria-describedby={describedBy}
        aria-invalid={error ? true : undefined}
        checked={rule.enabled}
        disabled={disabled}
        onCheckedChange={(enabled) => onChange({ ...rule, enabled })}
      />
      <MoreMenu label={labels.menu(n)} variant="quiet" disabled={disabled} data-action="menu">
        {onEdit && (
          <DropdownMenuItem onSelect={onEdit}>
            <Pencil aria-hidden />
            {labels.edit}
          </DropdownMenuItem>
        )}
        <DropdownMenuItem tone="danger" onSelect={onRemove}>
          <Trash2 aria-hidden />
          {labels.remove}
        </DropdownMenuItem>
      </MoreMenu>
    </li>
  )
}

function RoutingRuleEditor({
  rules,
  exits,
  defaultExitId,
  onRulesChange,
  onDefaultExitChange,
  onAdd,
  onEdit,
  errors,
  error,
  limit = 200,
  disabled = false,
  labels: labelOverrides,
  className,
  ...props
}: RoutingRuleEditorProps) {
  const labels = { ...defaultRoutingRuleEditorLabels, ...labelOverrides }
  const headingId = useId()
  const cap = Math.max(0, Math.floor(Number.isFinite(limit) ? limit : 0))
  const shown = rules.slice(0, cap)
  const full = rules.length >= cap
  const hidden = rules.length - shown.length
  const sectionRef = useRef<HTMLElement>(null)
  const pendingFocus = useRef<{ ruleId: string | null; action: "up" | "down" | "menu" } | null>(null)
  const [announcement, setAnnouncement] = useState("")

  useEffect(() => {
    const pending = pendingFocus.current
    const section = sectionRef.current
    if (!pending || !section) return
    pendingFocus.current = null
    const row = pending.ruleId ? section.querySelector(`[data-rule-id="${CSS.escape(pending.ruleId)}"]`) : null
    const opposite = pending.action === "up" ? "down" : "up"
    const candidates = row
      ? [`[data-action="${pending.action}"]`, `[data-action="${opposite}"]`, '[data-action="menu"]']
      : []
    for (const selector of candidates) {
      const target = row?.querySelector<HTMLElement>(selector)
      if (target && !target.matches(":disabled")) {
        target.focus()
        return
      }
    }
    section.querySelector<HTMLElement>('[data-slot="routing-rule-editor-add"]:not(:disabled)')?.focus()
  })

  const move = (rule: RoutingRule, index: number, delta: number) => {
    const target = Math.max(0, Math.min(rules.length - 1, index + delta))
    pendingFocus.current = { ruleId: rule.id, action: delta < 0 ? "up" : "down" }
    setAnnouncement(labels.moved(target + 1))
    onRulesChange(moveItem(rules, index, delta))
  }

  const remove = (rule: RoutingRule, index: number) => {
    const neighbour = shown[index + 1] ?? shown[index - 1]
    pendingFocus.current = { ruleId: neighbour?.id ?? null, action: "menu" }
    setAnnouncement(labels.removed)
    onRulesChange(rules.filter((r) => r.id !== rule.id))
  }

  return (
    <section
      ref={sectionRef}
      data-slot="routing-rule-editor"
      aria-labelledby={headingId}
      className={cn("grid min-w-0 gap-1.5", className)}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 px-1">
        <h2 id={headingId} className="text-2xs font-semibold text-muted-foreground">
          {labels.title}
        </h2>
        <span className="min-w-0 flex-1 truncate text-2xs text-muted-foreground" title={labels.hint}>
          {labels.hint}
        </span>
        {onAdd && (
          <Button size="sm" data-slot="routing-rule-editor-add" disabled={disabled || full} onClick={onAdd}>
            <Plus aria-hidden />
            {labels.add}
          </Button>
        )}
      </div>
      {error && (
        <p
          data-slot="routing-rule-editor-error"
          role="alert"
          className="px-1 text-xs text-danger [overflow-wrap:anywhere]"
          dir="auto"
        >
          {error}
        </p>
      )}
      <ol
        aria-label={labels.list}
        className="grid min-w-0 divide-y divide-border overflow-hidden rounded-lg border border-border bg-surface"
      >
        {shown.length === 0 && (
          <li className="min-w-0">
            <Empty title={labels.emptyTitle} description={labels.emptyDescription} className="py-4" />
          </li>
        )}
        {shown.map((rule, index) => (
          <RuleRow
            key={rule.id}
            rule={rule}
            index={index}
            count={shown.length}
            exits={exits}
            labels={labels}
            error={errors?.[rule.id]}
            disabled={disabled}
            onChange={(changed) => onRulesChange(replaceRule(rules, changed))}
            onMove={(delta) => move(rule, index, delta)}
            onRemove={() => remove(rule, index)}
            onEdit={onEdit ? () => onEdit(rule.id) : undefined}
          />
        ))}
        {hidden > 0 && (
          <li
            data-slot="routing-rule-more"
            className="min-w-0 px-3 py-2 text-xs text-muted-foreground tabular-nums [overflow-wrap:anywhere]"
          >
            {labels.more(hidden)}
          </li>
        )}
        <li
          data-slot="routing-rule-default"
          className="flex min-h-13 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2 bg-background py-2 ps-3 pe-2.5"
        >
          <span aria-hidden className={indexBadge}>
            <Ellipsis />
          </span>
          <span className="min-w-0 flex-1 truncate text-sm font-semibold">{labels.everythingElse}</span>
          {arrow}
          <ExitPicker
            label={labels.everythingElse}
            exits={exits}
            value={defaultExitId}
            disabled={disabled}
            onValueChange={onDefaultExitChange}
          />
        </li>
      </ol>
      <p data-slot="routing-rule-editor-status" aria-live="polite" className="sr-only">
        {announcement}
      </p>
    </section>
  )
}

export { RoutingRuleEditor }
