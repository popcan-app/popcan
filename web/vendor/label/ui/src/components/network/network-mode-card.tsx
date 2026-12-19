import { Globe, Lock, WifiOff } from "lucide-react"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"

export type NetworkMode = "direct" | "vpn" | "offline"

export const networkModes: readonly NetworkMode[] = ["direct", "vpn", "offline"]

export interface NetworkModeText {
  label: string
  description: string
}

export type NetworkModeCardLabels = Record<NetworkMode, NetworkModeText>

export const networkModeCardLabels: NetworkModeCardLabels = {
  direct: { label: "Direct", description: "Traffic leaves through the server's own connection" },
  vpn: { label: "VPN", description: "Traffic goes through a VPN connection" },
  offline: { label: "Offline", description: "No traffic leaves the device" },
}

const icons: Record<NetworkMode, ReactNode> = {
  direct: <Globe />,
  vpn: <Lock />,
  offline: <WifiOff />,
}

const iconTones: Record<NetworkMode, string> = {
  direct: "group-data-[state=checked]:bg-ok-soft group-data-[state=checked]:text-ok",
  vpn: "group-data-[state=checked]:bg-primary-soft group-data-[state=checked]:text-primary",
  offline: "group-data-[state=checked]:bg-warn-soft group-data-[state=checked]:text-warn",
}

export interface NetworkModeCardProps extends Omit<
  ComponentProps<"section">,
  "title" | "onChange" | "defaultValue" | "dir"
> {
  title: ReactNode
  value: NetworkMode
  onValueChange: (mode: NetworkMode) => void
  modes?: readonly NetworkMode[]
  text?: Partial<Record<NetworkMode, Partial<NetworkModeText>>>
  details?: Partial<Record<NetworkMode, ReactNode>>
  disabled?: boolean
  disabledModes?: readonly NetworkMode[]
  pending?: NetworkMode | null
  description?: ReactNode
}

const noModes: readonly NetworkMode[] = []

function isMode(value: string): value is NetworkMode {
  return value === "direct" || value === "vpn" || value === "offline"
}

function NetworkModeCard({
  title,
  value,
  onValueChange,
  modes = networkModes,
  text,
  details,
  disabled = false,
  disabledModes = noModes,
  pending = null,
  description,
  className,
  ...props
}: NetworkModeCardProps) {
  const titleId = useId()
  const descriptionId = useId()
  return (
    <section
      data-slot="network-mode-card"
      aria-labelledby={titleId}
      className={cn("grid min-w-0 gap-3 rounded-lg border border-border bg-surface p-3.5", className)}
      {...props}
    >
      <div className="grid min-w-0 gap-0.5">
        <h3 id={titleId} className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
          {title}
        </h3>
        {description && (
          <p id={descriptionId} className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {description}
          </p>
        )}
      </div>
      <RadioGroupPrimitive.Root
        data-slot="network-mode-options"
        value={value}
        onValueChange={(next) => {
          if (isMode(next)) onValueChange(next)
        }}
        disabled={disabled}
        aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined}
        aria-busy={pending !== null || undefined}
        className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(100%,10rem),1fr))] gap-2.5"
      >
        {modes.map((mode) => {
          const copy = { ...networkModeCardLabels[mode], ...text?.[mode] }
          const detail = details?.[mode]
          return (
            <RadioGroupPrimitive.Item
              key={mode}
              value={mode}
              disabled={disabledModes.includes(mode)}
              data-slot="network-mode-option"
              data-mode={mode}
              data-pending={pending === mode || undefined}
              className={cn(
                "group grid min-w-0 content-start gap-1.5 rounded-2xl bg-surface p-3 text-start shadow-raise outline-hidden",
                "data-[state=checked]:shadow-card data-[state=checked]:ring-2 data-[state=checked]:ring-primary",
                "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-45 not-disabled:hover:bg-hover",
              )}
            >
              <span className="flex min-w-0 items-center gap-2">
                <span
                  aria-hidden
                  className={cn(
                    "grid size-7.5 shrink-0 place-items-center rounded-lg bg-surface-2 text-muted-foreground [&_svg]:size-3.5",
                    iconTones[mode],
                    pending === mode && "motion-safe:animate-pulse",
                  )}
                >
                  {icons[mode]}
                </span>
                <span className="min-w-0 flex-1 truncate text-sm font-semibold" title={copy.label}>
                  {copy.label}
                </span>
                <span
                  aria-hidden
                  className="size-4 shrink-0 rounded-full inset-ring-[1.5px] inset-ring-border group-data-[state=checked]:inset-ring-[5px] group-data-[state=checked]:inset-ring-primary"
                />
              </span>
              <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{copy.description}</span>
              {detail && <span className="min-w-0 text-xs [overflow-wrap:anywhere]">{detail}</span>}
            </RadioGroupPrimitive.Item>
          )
        })}
      </RadioGroupPrimitive.Root>
    </section>
  )
}

export { NetworkModeCard }
