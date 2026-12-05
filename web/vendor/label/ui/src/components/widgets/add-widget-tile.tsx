import { Plus } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface AddWidgetTileProps extends Omit<ComponentProps<"button">, "children"> {
  label?: string
  icon?: ReactNode
}

export interface AddWidgetTileLabels {
  label: string
}

export const addWidgetTileLabels: AddWidgetTileLabels = {
  label: "Ask an agent for a widget",
}

const plus = <Plus aria-hidden />

function AddWidgetTile({
  label = addWidgetTileLabels.label,
  icon = plus,
  type = "button",
  className,
  ...props
}: AddWidgetTileProps) {
  return (
    <button
      data-slot="add-widget-tile"
      type={type}
      className={cn(
        "squircle grid min-h-29.5 min-w-0 content-center justify-items-center gap-1.5 rounded-3xl border-[1.5px] border-dashed border-border p-3.5 text-center font-medium text-muted-foreground",
        "not-disabled:hover:bg-hover not-disabled:hover:text-foreground disabled:opacity-45 [&_svg]:size-5 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      <span aria-hidden className="contents">
        {icon}
      </span>
      <span dir="auto" className="max-w-full [overflow-wrap:anywhere]">
        {label}
      </span>
    </button>
  )
}

export { AddWidgetTile }
