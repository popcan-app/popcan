import { CircleAlert, LoaderCircle, Moon, Smartphone, Tablet } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { type DeviceKind, type DeviceState, deviceStateLabels } from "./device-state"

const sizes = {
  sm: { phone: "w-5 rounded-sm p-px", tablet: "w-8 rounded-sm p-px" },
  md: { phone: "w-8 rounded-md p-0.5", tablet: "w-12 rounded-md p-0.5" },
  lg: { phone: "w-16 rounded-xl p-1", tablet: "w-24 rounded-lg p-1" },
} as const

const iconSizes = { sm: "[&_svg]:size-3", md: "[&_svg]:size-3.5", lg: "[&_svg]:size-5" } as const

export interface DeviceThumbProps extends Omit<ComponentProps<"span">, "children"> {
  kind?: DeviceKind
  state?: DeviceState
  src?: string
  size?: keyof typeof sizes
  label?: string
}

function ThumbIcon({ kind, state }: { kind: DeviceKind; state: DeviceState }) {
  if (state === "asleep") return <Moon aria-hidden />
  if (state === "failed") return <CircleAlert aria-hidden className="text-danger" />
  if (state === "waking" || state === "sleeping")
    return <LoaderCircle aria-hidden className="motion-safe:animate-spin" />
  return kind === "tablet" ? <Tablet aria-hidden /> : <Smartphone aria-hidden />
}

function DeviceThumb({
  kind = "phone",
  state = "online",
  src,
  size = "md",
  label,
  className,
  ...props
}: DeviceThumbProps) {
  const showShot = Boolean(src) && state !== "asleep" && state !== "failed"
  const name = label ? `${label}, ${deviceStateLabels[state]}` : undefined
  return (
    <span
      data-slot="device-thumb"
      data-kind={kind}
      data-state={state}
      role={name ? "img" : undefined}
      aria-label={name}
      aria-hidden={name ? undefined : true}
      title={name}
      className={cn(
        "relative inline-block shrink-0 bg-stage ring-1 ring-border",
        kind === "tablet" ? "aspect-4/3" : "aspect-9/19",
        sizes[size][kind],
        className,
      )}
      {...props}
    >
      <span
        className={cn(
          "grid size-full place-items-center overflow-hidden text-stage-foreground/70",
          size === "lg" ? "rounded-lg" : "rounded-xs",
          iconSizes[size],
        )}
      >
        {showShot ? (
          <img src={src} alt="" className={cn("size-full object-cover", state !== "online" && "opacity-60")} />
        ) : (
          <ThumbIcon kind={kind} state={state} />
        )}
      </span>
    </span>
  )
}

export { DeviceThumb }
