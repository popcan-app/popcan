import { Plus } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { tagVariants } from "./tag"

export interface DeviceChipProps extends Omit<ComponentProps<"button">, "children"> {
  name: string
  icon?: ReactNode
  installed?: boolean
  installLabel?: (name: string) => string
}

export interface DeviceChipLabels {
  installLabel: (name: string) => string
}

export const deviceChipLabels: DeviceChipLabels = {
  installLabel: (name) => `Install on ${name}`,
}

function DeviceChip({
  name,
  icon,
  installed = true,
  installLabel = deviceChipLabels.installLabel,
  type = "button",
  className,
  ...props
}: DeviceChipProps) {
  const text = installed ? name : installLabel(name)
  return (
    <button
      data-slot="device-chip"
      data-installed={installed || undefined}
      type={type}
      title={text}
      className={cn(
        tagVariants({ tone: installed ? "neutral" : "outline" }),
        "squircle min-h-6 px-2 not-disabled:hover:text-foreground disabled:opacity-45",
        className,
      )}
      {...props}
    >
      {installed ? (
        icon && (
          <span aria-hidden className="contents">
            {icon}
          </span>
        )
      ) : (
        <Plus aria-hidden />
      )}
      <span className="min-w-0 truncate" dir="auto">
        {text}
      </span>
    </button>
  )
}

export { DeviceChip }
