import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface KeyValueGridItem {
  id?: string
  label: string
  value: ReactNode
  mono?: boolean
  hint?: ReactNode
}

const sizes = {
  sm: "grid-cols-[repeat(auto-fill,minmax(min(8rem,100%),1fr))]",
  md: "grid-cols-[repeat(auto-fill,minmax(min(11rem,100%),1fr))]",
  lg: "grid-cols-[repeat(auto-fill,minmax(min(15rem,100%),1fr))]",
} as const

export interface KeyValueGridProps extends Omit<ComponentProps<"dl">, "children"> {
  items: readonly KeyValueGridItem[]
  size?: keyof typeof sizes
  emptyValue?: ReactNode
}

function isBlank(value: ReactNode): boolean {
  return value === null || value === undefined || value === false || value === ""
}

function KeyValueGrid({ items, size = "md", emptyValue = "—", className, ...props }: KeyValueGridProps) {
  return (
    <dl data-slot="key-value-grid" className={cn("grid min-w-0 gap-x-4 gap-y-3", sizes[size], className)} {...props}>
      {items.map((item, index) => (
        <div
          key={item.id ?? `${index}-${item.label}`}
          data-slot="key-value-grid-item"
          className="grid min-w-0 content-start gap-0.5"
        >
          <dt className="min-w-0 truncate text-xs text-muted-foreground" title={item.label} dir="auto">
            {item.label}
          </dt>
          <dd
            className={cn(
              "min-w-0 text-sm [overflow-wrap:anywhere]",
              item.mono && "font-mono text-xs",
              isBlank(item.value) && "text-muted-foreground",
            )}
            dir="auto"
          >
            {isBlank(item.value) ? emptyValue : item.value}
          </dd>
          {item.hint && (
            <dd className="min-w-0 text-2xs text-muted-foreground [overflow-wrap:anywhere]">{item.hint}</dd>
          )}
        </div>
      ))}
    </dl>
  )
}

export { KeyValueGrid }
