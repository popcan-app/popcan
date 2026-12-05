import { ChevronRight, TriangleAlert } from "lucide-react"
import { motion } from "motion/react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { Collapse } from "../motion/collapse"
import { spring } from "../motion/tokens"
import { RiskyPill } from "./settings/capability-picker"

export interface PermissionItem {
  id: string
  label: string
  description?: string
  risky?: boolean
}

export type PermissionChange = "added" | "removed" | "unchanged"

export interface PermissionsDeltaLabels {
  added: string
  removed: string
  unchanged: (count: number) => string
  empty: string
  risky: string
  riskySummary: (risky: readonly PermissionItem[]) => string
  more: (count: number) => string
}

export const defaultPermissionsDeltaLabels: PermissionsDeltaLabels = {
  added: "Added",
  removed: "Removed",
  unchanged: (count) => `${count} unchanged`,
  empty: "No permission changes",
  risky: "Risky",
  riskySummary: (risky) =>
    risky.length === 1
      ? `1 risky permission added: ${risky[0]?.label ?? ""}`
      : `${risky.length} risky permissions added`,
  more: (count) => `and ${count} more`,
}

export interface PermissionsDeltaProps extends Omit<ComponentProps<"section">, "children"> {
  added?: readonly PermissionItem[]
  removed?: readonly PermissionItem[]
  unchanged?: readonly PermissionItem[]
  unchangedOpen?: boolean
  defaultUnchangedOpen?: boolean
  onUnchangedOpenChange?: (open: boolean) => void
  maxItems?: number
  headingLevel?: HeadingLevel
  labels?: Partial<PermissionsDeltaLabels>
}

export type HeadingLevel = 2 | 3 | 4 | 5 | 6

const noItems: readonly PermissionItem[] = []

const glyphs: Record<PermissionChange, string> = { added: "+", removed: "−", unchanged: "·" }

const rowTone: Record<PermissionChange, string> = {
  added: "bg-ok-soft",
  removed: "bg-surface-2",
  unchanged: "",
}

const glyphTone: Record<PermissionChange, string> = {
  added: "bg-ok/20 text-ok",
  removed: "bg-muted text-muted-foreground",
  unchanged: "text-muted-foreground",
}

function capOf(max: number) {
  return Number.isFinite(max) ? Math.max(1, Math.floor(max)) : 100
}

interface ListProps {
  change: PermissionChange
  items: readonly PermissionItem[]
  labelledBy: string
  max: number
  labels: PermissionsDeltaLabels
}

function PermissionList({ change, items, labelledBy, max, labels }: ListProps) {
  const shown = items.slice(0, max)
  const rest = items.length - shown.length
  return (
    <>
      <ul aria-labelledby={labelledBy} className="m-0 grid min-w-0 list-none gap-1 p-0">
        {shown.map((item) => (
          <li
            key={item.id}
            data-slot="permissions-delta-item"
            data-change={change}
            data-risky={(change === "added" && item.risky) || undefined}
            className={cn("flex min-w-0 flex-wrap items-start gap-x-2 gap-y-1 rounded-md px-2 py-1.5", rowTone[change])}
          >
            <span
              aria-hidden
              className={cn(
                "grid size-4.5 shrink-0 place-items-center rounded-full font-mono text-xs leading-none font-semibold",
                glyphTone[change],
              )}
            >
              {glyphs[change]}
            </span>
            <span className="grid min-w-0 flex-1 basis-40">
              <span
                className={cn(
                  "min-w-0 text-sm [overflow-wrap:anywhere]",
                  change === "added" && "font-medium",
                  change === "removed" && "text-muted-foreground line-through",
                )}
                dir="auto"
              >
                {item.label}
              </span>
              {item.description && (
                <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                  {item.description}
                </span>
              )}
            </span>
            {change === "added" && item.risky && <RiskyPill label={labels.risky} className="mt-px" />}
          </li>
        ))}
      </ul>
      {rest > 0 && (
        <p data-slot="permissions-delta-more" className="min-w-0 ps-2 text-xs text-muted-foreground tabular-nums">
          {labels.more(rest)}
        </p>
      )}
    </>
  )
}

const headingTags = { 2: "h2", 3: "h3", 4: "h4", 5: "h5", 6: "h6" } as const

function Heading({
  id,
  glyph,
  level,
  children,
}: {
  id: string
  glyph: string
  level: HeadingLevel
  children: ReactNode
}) {
  const Tag = headingTags[level] ?? "h3"
  return (
    <Tag id={id} className="m-0 flex min-w-0 items-center gap-1.5 text-xs font-semibold text-muted-foreground">
      <span aria-hidden className="font-mono">
        {glyph}
      </span>
      <span className="min-w-0 truncate">{children}</span>
    </Tag>
  )
}

function PermissionsDelta({
  added = noItems,
  removed = noItems,
  unchanged = noItems,
  unchangedOpen,
  defaultUnchangedOpen = false,
  onUnchangedOpenChange,
  maxItems = 100,
  headingLevel = 3,
  labels: labelOverrides,
  className,
  ...props
}: PermissionsDeltaProps) {
  const labels = { ...defaultPermissionsDeltaLabels, ...labelOverrides }
  const baseId = useId()
  const [open, setOpen] = useControllable(unchangedOpen, defaultUnchangedOpen, onUnchangedOpenChange)
  const max = capOf(maxItems)
  const risky = added.filter((item) => item.risky)
  const changed = added.length + removed.length > 0

  return (
    <section data-slot="permissions-delta" className={cn("grid min-w-0 gap-3", className)} {...props}>
      {!changed && (
        <p data-slot="permissions-delta-empty" className="min-w-0 text-sm text-muted-foreground">
          {labels.empty}
        </p>
      )}
      {risky.length > 0 && (
        <p
          data-slot="permissions-delta-risky"
          className="flex min-w-0 items-start gap-1.5 rounded-lg bg-warn-soft p-2.5 text-xs text-warn [overflow-wrap:anywhere]"
        >
          <TriangleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
          <span className="min-w-0">{labels.riskySummary(risky)}</span>
        </p>
      )}
      {added.length > 0 && (
        <div data-slot="permissions-delta-added" className="grid min-w-0 gap-1.5">
          <Heading id={`${baseId}-a`} glyph={glyphs.added} level={headingLevel}>
            {labels.added}
          </Heading>
          <PermissionList change="added" items={added} labelledBy={`${baseId}-a`} max={max} labels={labels} />
        </div>
      )}
      {removed.length > 0 && (
        <div data-slot="permissions-delta-removed" className="grid min-w-0 gap-1.5">
          <Heading id={`${baseId}-r`} glyph={glyphs.removed} level={headingLevel}>
            {labels.removed}
          </Heading>
          <PermissionList change="removed" items={removed} labelledBy={`${baseId}-r`} max={max} labels={labels} />
        </div>
      )}
      {unchanged.length > 0 && (
        <div data-slot="permissions-delta-unchanged" className="grid min-w-0 gap-1.5">
          <button
            type="button"
            id={`${baseId}-u`}
            aria-expanded={open}
            aria-controls={`${baseId}-ub`}
            onClick={() => setOpen(!open)}
            className="flex min-h-6 w-full min-w-0 items-center gap-1.5 rounded-md text-start text-xs font-semibold text-muted-foreground outline-none not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            <span aria-hidden className="flex shrink-0 rtl:-scale-x-100">
              <motion.span initial={false} animate={{ rotate: open ? 90 : 0 }} transition={spring.ui} className="flex">
                <ChevronRight className="size-3.5" />
              </motion.span>
            </span>
            <span className="min-w-0 truncate tabular-nums">{labels.unchanged(unchanged.length)}</span>
          </button>
          <Collapse open={open} id={`${baseId}-ub`}>
            <PermissionList change="unchanged" items={unchanged} labelledBy={`${baseId}-u`} max={max} labels={labels} />
          </Collapse>
        </div>
      )}
    </section>
  )
}

export { PermissionsDelta }
