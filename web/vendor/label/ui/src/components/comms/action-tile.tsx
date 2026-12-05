import type { ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, type ButtonProps } from "../button"

export type ActionTileTone = "primary" | "danger"

export interface ActionTileProps extends Omit<ButtonProps, "children" | "variant" | "size" | "asChild" | "loading"> {
  icon: ReactNode
  label: string
  tone?: ActionTileTone
  disabledReason?: string
}

function ActionTile({ icon, label, tone = "primary", disabledReason, disabled, className, ...props }: ActionTileProps) {
  return (
    <Button
      data-slot="action-tile"
      data-tone={tone}
      disabled={Boolean(disabled) || disabledReason !== undefined}
      title={disabledReason ?? label}
      className={cn(
        "group/action squircle grid max-w-full min-w-16 justify-items-center gap-1 rounded-2xl px-1.5 pt-2 pb-1.5 text-label [&_svg]:size-4 disabled:text-muted-foreground disabled:opacity-100",
        tone === "danger" ? "text-danger" : "text-primary",
        className,
      )}
      {...props}
    >
      <span
        aria-hidden
        className={cn(
          "grid size-8.5 place-items-center rounded-full group-disabled/action:bg-muted",
          tone === "danger" ? "bg-danger-soft" : "bg-primary-soft",
        )}
      >
        {icon}
      </span>
      <span className="max-w-full min-w-0 truncate" dir="auto">
        {label}
      </span>
      {disabledReason && <span className="sr-only">{`, ${disabledReason}`}</span>}
    </Button>
  )
}

export { ActionTile }
