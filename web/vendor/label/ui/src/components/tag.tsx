import { cva, type VariantProps } from "class-variance-authority"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

const tagVariants = cva(
  "inline-flex max-w-full min-w-0 shrink-0 items-center gap-1 font-medium whitespace-nowrap [&_svg]:shrink-0",
  {
    variants: {
      tone: {
        neutral: "bg-muted text-muted-foreground",
        primary: "bg-primary-soft text-primary",
        agent: "bg-agent-soft text-agent",
        ok: "bg-ok-soft text-ok",
        warn: "bg-warn-soft text-warn",
        danger: "bg-danger-soft text-danger",
        outline: "bg-transparent text-muted-foreground inset-ring inset-ring-border",
      },
      size: {
        sm: "min-h-4 px-1 text-2xs [&_svg]:size-3",
        md: "min-h-4.5 px-1.5 py-px text-label [&_svg]:size-3.5",
      },
      shape: {
        tag: "rounded-sm",
        pill: "rounded-full",
      },
      mono: {
        true: "font-mono tracking-tight",
        false: "",
      },
    },
    compoundVariants: [{ size: "md", mono: true, className: "text-2xs" }],
    defaultVariants: { tone: "neutral", size: "md", shape: "tag", mono: false },
  },
)

export interface TagProps extends ComponentProps<"span">, VariantProps<typeof tagVariants> {}

function Tag({ tone, size, shape, mono, className, children, ...props }: TagProps) {
  return (
    <span
      data-slot="tag"
      data-tone={tone ?? "neutral"}
      className={cn(tagVariants({ tone, size, shape, mono }), className)}
      {...props}
    >
      {typeof children === "string" ? (
        <span className="min-w-0 truncate" dir="auto">
          {children}
        </span>
      ) : (
        children
      )}
    </span>
  )
}

export interface PillProps extends Omit<TagProps, "shape"> {
  live?: boolean
}

function Pill({ live = false, children, ...props }: PillProps) {
  return (
    <Tag shape="tag" data-live={live || undefined} {...props}>
      {live && (
        <span
          data-slot="pill-live"
          aria-hidden
          className="size-1.5 shrink-0 rounded-full bg-current animate-live-pulse"
        />
      )}
      {typeof children === "string" ? (
        <span className="min-w-0 truncate" dir="auto">
          {children}
        </span>
      ) : (
        children
      )}
    </Tag>
  )
}

export interface ChipProps extends Omit<ComponentProps<"button">, "children"> {
  pressed?: boolean
  count?: ReactNode
  children: ReactNode
}

function Chip({ pressed, count, className, children, type = "button", ...props }: ChipProps) {
  return (
    <button
      data-slot="chip"
      type={type}
      aria-pressed={pressed}
      className={cn(
        "inline-flex min-h-6 max-w-full min-w-0 shrink-0 items-center gap-1.25 rounded-full bg-muted px-2.25 text-xs font-medium whitespace-nowrap text-muted-foreground",
        "not-disabled:not-aria-pressed:hover:text-foreground aria-pressed:bg-foreground aria-pressed:text-background disabled:opacity-45",
        "[&_svg]:size-3.5 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      {typeof children === "string" ? (
        <span className="min-w-0 truncate" dir="auto">
          {children}
        </span>
      ) : (
        children
      )}
      {count !== undefined && count !== null && (
        <span data-slot="chip-count" className="shrink-0 opacity-70 tabular-nums">
          {count}
        </span>
      )}
    </button>
  )
}

export { Chip, Pill, Tag, tagVariants }
