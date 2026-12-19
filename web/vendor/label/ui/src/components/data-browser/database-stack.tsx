import { motion, type HTMLMotionProps } from "motion/react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { composeHandlers } from "../../motion/compose"
import { usePress } from "../../motion/use-press"
import { visibleFiles } from "./cells"

export interface DatabaseFile {
  name: string
  size?: string
}

export interface DatabaseStackProps extends Omit<HTMLMotionProps<"button">, "children"> {
  name: string
  description?: ReactNode
  icon?: ReactNode
  files: readonly DatabaseFile[]
  selected?: boolean
  moreText?: (hidden: number) => string
  countLabel?: (count: number) => string
}

const layerClass = [
  "-translate-y-1 scale-x-95 opacity-78 group-not-disabled:group-hover:-translate-y-1.5",
  "-translate-y-2 scale-x-90 opacity-56 group-not-disabled:group-hover:-translate-y-3",
  "-translate-y-3 scale-x-85 opacity-34 group-not-disabled:group-hover:-translate-y-4.5",
] as const

const offsetClass = ["", "mt-1", "mt-2", "mt-3"] as const

export interface DatabaseStackLabels {
  moreText: (hidden: number) => string
  countLabel: (count: number) => string
}

export const databaseStackLabels: DatabaseStackLabels = {
  moreText: (hidden) => `+${hidden} more`,
  countLabel: (count) => `${count} ${count === 1 ? "database" : "databases"}`,
}

function DatabaseStack({
  name,
  description,
  icon,
  files,
  selected = false,
  moreText = databaseStackLabels.moreText,
  countLabel = databaseStackLabels.countLabel,
  className,
  type = "button",
  disabled,
  style,
  onPointerDown,
  onPointerMove,
  onPointerUp,
  onPointerCancel,
  onPointerEnter,
  onPointerLeave,
  onKeyDown,
  onKeyUp,
  onBlur,
  ...props
}: DatabaseStackProps) {
  const press = usePress<HTMLButtonElement>({ lift: 0.6, tilt: 0.6, disabled })
  const { shown, hidden } = visibleFiles(files)
  const layers = Math.max(0, Math.min(files.length, 4) - 1)
  return (
    <motion.button
      data-slot="database-stack"
      type={type}
      disabled={disabled}
      aria-pressed={selected}
      aria-label={`${name}, ${countLabel(files.length)}`}
      className={cn(
        "squircle group relative block w-full min-w-0 rounded-lg-plus text-start outline-hidden focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring disabled:opacity-45",
        offsetClass[layers],
        className,
      )}
      style={{ ...press.style, ...style }}
      onPointerDown={composeHandlers(onPointerDown, press.handlers.onPointerDown)}
      onPointerMove={composeHandlers(onPointerMove, press.handlers.onPointerMove)}
      onPointerUp={composeHandlers(onPointerUp, press.handlers.onPointerUp)}
      onPointerCancel={composeHandlers(onPointerCancel, press.handlers.onPointerCancel)}
      onPointerEnter={composeHandlers(onPointerEnter, press.handlers.onPointerEnter)}
      onPointerLeave={composeHandlers(onPointerLeave, press.handlers.onPointerLeave)}
      onKeyDown={composeHandlers(onKeyDown, press.handlers.onKeyDown)}
      onKeyUp={composeHandlers(onKeyUp, press.handlers.onKeyUp)}
      onBlur={composeHandlers(onBlur, press.handlers.onBlur)}
      {...props}
    >
      <span aria-hidden className="pointer-events-none absolute inset-0">
        {layerClass.slice(0, layers).map((layer) => (
          <span
            key={layer}
            className={cn(
              "squircle absolute inset-0 rounded-lg-plus border border-border bg-surface transition-transform motion-reduce:transition-none",
              layer,
            )}
          />
        ))}
      </span>
      <span
        className={cn(
          "squircle relative grid min-w-0 gap-1.5 rounded-lg-plus border bg-surface px-2.5 py-2 shadow-raise",
          selected ? "border-ring ring-1 ring-ring" : "border-border/70",
        )}
      >
        <span className="flex min-w-0 items-center gap-2">
          {icon && (
            <span aria-hidden className="grid min-w-5 shrink-0 place-items-center [&>svg]:size-4">
              {icon}
            </span>
          )}
          <span className="grid min-w-0 flex-1 leading-tight">
            <span className="truncate text-sm font-semibold" dir="auto" title={name}>
              {name}
            </span>
            {description && <span className="truncate text-2xs text-muted-foreground">{description}</span>}
          </span>
          <span className="shrink-0 rounded-sm bg-muted px-1.5 py-px text-2xs font-medium text-muted-foreground tabular-nums">
            {files.length}
          </span>
        </span>
        {files.length > 0 && (
          <span className="grid min-w-0 gap-0.5">
            {shown.map((file) => (
              <span
                key={file.name}
                data-slot="database-stack-file"
                className="flex min-h-5 min-w-0 items-center gap-2 rounded-sm bg-muted px-1.5"
              >
                <span className="min-w-0 flex-1 truncate font-mono text-label" title={file.name}>
                  {file.name}
                </span>
                {file.size && <span className="shrink-0 text-2xs text-muted-foreground tabular-nums">{file.size}</span>}
              </span>
            ))}
            {hidden > 0 && (
              <span data-slot="database-stack-more" className="px-1.5 text-label text-muted-foreground tabular-nums">
                {moreText(hidden)}
              </span>
            )}
          </span>
        )}
      </span>
    </motion.button>
  )
}

export type DatabaseStackGridProps = ComponentProps<"div">

function DatabaseStackGrid({ className, ...props }: DatabaseStackGridProps) {
  return (
    <div
      data-slot="database-stack-grid"
      className={cn(
        "grid min-w-0 grid-cols-[repeat(auto-fill,minmax(12.5rem,1fr))] gap-x-2.5 gap-y-3.5 pb-1.5",
        className,
      )}
      {...props}
    />
  )
}

export { DatabaseStack, DatabaseStackGrid }
