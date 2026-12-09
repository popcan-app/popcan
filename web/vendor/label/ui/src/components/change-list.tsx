import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { Tag, type TagProps } from "./tag"

export type ChangeItemKind = "added" | "changed" | "removed"

const kindTones: Record<ChangeItemKind, NonNullable<TagProps["tone"]>> = {
  added: "ok",
  changed: "warn",
  removed: "danger",
}

export interface ChangeItemLabels {
  added: string
  changed: string
  removed: string
}

export const changeItemLabels: ChangeItemLabels = {
  added: "New",
  changed: "Changed",
  removed: "Removed",
}

export interface ChangeGroupProps extends Omit<ComponentProps<"section">, "title"> {
  title: string
  count?: number
  headingAs?: "h2" | "h3" | "h4"
}

function ChangeGroup({ title, count, headingAs: Heading = "h3", className, children, ...props }: ChangeGroupProps) {
  const headingId = useId()
  const heading = count === undefined ? title : `${title} · ${count}`
  return (
    <section
      data-slot="change-group"
      aria-labelledby={headingId}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <Heading
        id={headingId}
        data-slot="change-group-heading"
        dir="auto"
        title={heading}
        className="min-w-0 truncate text-xs font-semibold tracking-wide text-muted-foreground uppercase tabular-nums"
      >
        {heading}
      </Heading>
      <ul data-slot="change-group-list" className="grid min-w-0 gap-2">
        {children}
      </ul>
    </section>
  )
}

export interface ChangeItemProps extends Omit<ComponentProps<"li">, "title"> {
  kind: ChangeItemKind
  title: string
  action?: ReactNode
  labels?: Partial<ChangeItemLabels>
}

function ChangeItem({ kind, title, action, labels: overrides, className, children, ...props }: ChangeItemProps) {
  const labels = { ...changeItemLabels, ...overrides }
  return (
    <li
      data-slot="change-item"
      data-kind={kind}
      className={cn(
        "squircle flex min-w-0 flex-wrap items-start gap-x-3 gap-y-1.5 rounded-xl p-3 inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <Tag data-slot="change-item-kind" tone={kindTones[kind]} className="mt-px">
        {labels[kind]}
      </Tag>
      <div data-slot="change-item-body" className="grid min-w-0 flex-1 basis-48 gap-1">
        <span dir="auto" className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
          {title}
        </span>
        {children && (
          <div
            data-slot="change-item-detail"
            dir="auto"
            className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]"
          >
            {children}
          </div>
        )}
      </div>
      {action && (
        <div data-slot="change-item-action" className="flex max-w-full min-w-0 shrink-0 items-center gap-1.5">
          {action}
        </div>
      )}
    </li>
  )
}

export { ChangeGroup, ChangeItem }
