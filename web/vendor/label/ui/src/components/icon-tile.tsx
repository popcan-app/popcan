import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export type IconTileTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger" | "brand"
export type IconTileVariant = "soft" | "solid"
export type IconTileSize = "sm" | "md" | "lg" | "xl"

const soft: Record<IconTileTone, string> = {
  neutral: "bg-muted text-muted-foreground",
  primary: "bg-primary-soft text-primary",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
  brand: "bg-brand/14 text-foreground",
}

const solid: Record<IconTileTone, string> = {
  neutral: "bg-foreground text-background",
  primary: "bg-primary text-primary-foreground",
  agent: "bg-agent text-agent-foreground",
  ok: "bg-ok text-surface",
  warn: "bg-warn text-surface",
  danger: "bg-danger text-danger-foreground",
  brand: "bg-brand text-brand-foreground",
}

const sizes: Record<IconTileSize, string> = {
  sm: "size-6 rounded-md [&_svg]:size-3",
  md: "size-7.5 rounded-lg [&_svg]:size-3.5",
  lg: "size-9 rounded-lg [&_svg]:size-4.5",
  xl: "size-12 rounded-xl [&_svg]:size-6",
}

export interface IconTileProps extends Omit<ComponentProps<"span">, "children"> {
  icon: ReactNode
  tone?: IconTileTone
  variant?: IconTileVariant
  size?: IconTileSize
  label?: string
}

function IconTile({
  icon,
  tone = "neutral",
  variant = "soft",
  size = "md",
  label,
  className,
  ...props
}: IconTileProps) {
  return (
    <span
      data-slot="icon-tile"
      data-tone={tone}
      data-variant={variant}
      data-size={size}
      role={label ? "img" : undefined}
      aria-label={label || undefined}
      aria-hidden={label ? undefined : true}
      title={label || undefined}
      className={cn(
        "squircle grid shrink-0 place-items-center [&_svg]:shrink-0",
        (variant === "solid" ? solid : soft)[tone],
        sizes[size],
        className,
      )}
      {...props}
    >
      {icon}
    </span>
  )
}

export { IconTile }
