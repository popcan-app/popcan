import { Bot, Code, Globe, LayoutGrid, Plug, Smartphone, X, type LucideIcon } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Tag } from "../tag"
import { visibleCount } from "./vault"

export type BindingKind = "skill" | "agent" | "mcp" | "device" | "site" | "app"

const icons: Record<BindingKind, LucideIcon> = {
  skill: Code,
  agent: Bot,
  mcp: Plug,
  device: Smartphone,
  site: Globe,
  app: LayoutGrid,
}

export interface BindingItem {
  id: string
  kind: BindingKind
  label: string
  icon?: ReactNode
  removable?: boolean
}

const maxRendered = 200

export interface BindingChipsLabels {
  empty: string
  removeLabel: (label: string) => string
  showMoreLabel: (count: number) => string
  showLessLabel: string
}

export const bindingChipsLabels: BindingChipsLabels = {
  empty: "No bindings",
  removeLabel: (label) => `Remove ${label}`,
  showMoreLabel: (count) => `${count} more`,
  showLessLabel: "Show less",
}

export interface BindingChipsProps extends Omit<ComponentProps<"div">, "children"> {
  items: BindingItem[]
  label: string
  onRemove?: (id: string) => void
  disabled?: boolean
  action?: ReactNode
  empty?: ReactNode
  maxItems?: number
  expanded?: boolean
  defaultExpanded?: boolean
  onExpandedChange?: (expanded: boolean) => void
  removeLabel?: (label: string) => string
  showMoreLabel?: (hidden: number) => string
  showLessLabel?: string
}

function BindingChips({
  items,
  label,
  onRemove,
  disabled = false,
  action,
  empty = bindingChipsLabels.empty,
  maxItems = 12,
  expanded,
  defaultExpanded = false,
  onExpandedChange,
  removeLabel = bindingChipsLabels.removeLabel,
  showMoreLabel = bindingChipsLabels.showMoreLabel,
  showLessLabel = bindingChipsLabels.showLessLabel,
  className,
  ...props
}: BindingChipsProps) {
  const [open, setOpen] = useControllable(expanded, defaultExpanded, onExpandedChange)
  const { shown, hidden } = visibleCount(items.length, { maxItems, expanded: open, cap: maxRendered })
  const collapsible = items.length > Math.min(maxItems, maxRendered)
  return (
    <div data-slot="binding-chips" className={cn("flex min-w-0 flex-wrap items-center gap-1.5", className)} {...props}>
      {items.length === 0 ? (
        <span data-slot="binding-chips-empty" className="min-w-0 text-sm text-muted-foreground">
          {empty}
        </span>
      ) : (
        <ul aria-label={label} className="flex min-w-0 flex-wrap items-center gap-1.5">
          {items.slice(0, shown).map((item) => {
            const Icon = icons[item.kind]
            const removable = onRemove !== undefined && item.removable !== false
            return (
              <li key={item.id} className="flex max-w-full min-w-0">
                <Tag
                  data-slot="binding-chip"
                  data-kind={item.kind}
                  className={cn("[&_svg]:size-3.5", removable && "pe-0")}
                >
                  <span aria-hidden className={cn("grid shrink-0 place-items-center", disabled && "opacity-45")}>
                    {item.icon ?? <Icon />}
                  </span>
                  <span className={cn("min-w-0 truncate", disabled && "opacity-45")} dir="auto" title={item.label}>
                    {item.label}
                  </span>
                  {removable && (
                    <IconButton
                      data-slot="binding-chip-remove"
                      size="sm"
                      label={removeLabel(item.label)}
                      disabled={disabled}
                      onClick={() => onRemove(item.id)}
                    >
                      <X aria-hidden />
                    </IconButton>
                  )}
                </Tag>
              </li>
            )
          })}
        </ul>
      )}
      {collapsible && (
        <Button
          data-slot="binding-chips-toggle"
          variant="quiet"
          size="sm"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
        >
          {open ? showLessLabel : showMoreLabel(hidden)}
        </Button>
      )}
      {action}
    </div>
  )
}

export { BindingChips }
