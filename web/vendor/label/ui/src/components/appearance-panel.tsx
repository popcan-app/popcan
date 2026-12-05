import { looks as allLooks, lookAttributes, type Look, type LookId, type LookScheme } from "@popcan/tokens/looks"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { SwitchRow } from "./inspector"

export interface AppearanceLook extends Look {
  id: LookId
}

export interface AppearancePanelProps extends Omit<ComponentProps<"div">, "children"> {
  look: LookId
  onLookChange: (look: LookId) => void
  glass?: boolean
  onGlassChange?: (glass: boolean) => void
  followSystem?: boolean
  onFollowSystemChange?: (followSystem: boolean) => void
  looks?: readonly AppearanceLook[]
  disabled?: boolean
  lookLabel?: ReactNode
  looksLabel?: string
  glassLabel?: ReactNode
  glassDescription?: ReactNode
  followSystemLabel?: ReactNode
  followSystemDescription?: ReactNode
  schemeLabels?: Record<LookScheme, string>
  currentLabel?: string
}

export interface AppearancePanelLabels {
  lookLabel: string
  looksLabel: string
  glassLabel: string
  followSystemLabel: string
  schemeLabels: Record<LookScheme, string>
  currentLabel: string
}

export const appearancePanelLabels: AppearancePanelLabels = {
  lookLabel: "Look",
  looksLabel: "Look",
  glassLabel: "Frosted glass",
  followSystemLabel: "Match system",
  schemeLabels: { light: "Light", dark: "Dark" },
  currentLabel: "now",
}

function AppearancePanel({
  look,
  onLookChange,
  glass = false,
  onGlassChange,
  followSystem,
  onFollowSystemChange,
  looks = allLooks,
  disabled = false,
  lookLabel = appearancePanelLabels.lookLabel,
  looksLabel = appearancePanelLabels.looksLabel,
  glassLabel = appearancePanelLabels.glassLabel,
  glassDescription,
  followSystemLabel = appearancePanelLabels.followSystemLabel,
  followSystemDescription,
  schemeLabels = appearancePanelLabels.schemeLabels,
  currentLabel = appearancePanelLabels.currentLabel,
  className,
  ...props
}: AppearancePanelProps) {
  const labelId = useId()
  const handleLook = (value: string) => {
    const next = looks.find((item) => item.id === value)
    if (next) onLookChange(next.id)
  }
  const following = Boolean(onFollowSystemChange && followSystem)
  return (
    <div data-slot="appearance-panel" className={cn("grid min-w-0 gap-3", className)} {...props}>
      {onFollowSystemChange && (
        <SwitchRow
          label={followSystemLabel}
          description={followSystemDescription}
          checked={followSystem ?? false}
          onCheckedChange={onFollowSystemChange}
          disabled={disabled}
        />
      )}
      <div className="grid min-w-0 gap-2">
        {lookLabel != null && (
          <p id={labelId} className="min-w-0 truncate text-sm font-medium">
            {lookLabel}
          </p>
        )}
        <RadioGroupPrimitive.Root
          data-slot="appearance-looks"
          aria-labelledby={lookLabel != null ? labelId : undefined}
          aria-label={lookLabel != null ? undefined : looksLabel}
          value={following ? "" : look}
          onValueChange={handleLook}
          disabled={disabled}
          className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(7rem,100%),1fr))] gap-2.5"
        >
          {looks.map((item) => (
            <LookSwatch
              key={item.id}
              look={item}
              scheme={schemeLabels[item.scheme]}
              current={following && item.id === look ? currentLabel : undefined}
            />
          ))}
        </RadioGroupPrimitive.Root>
      </div>
      {onGlassChange && (
        <SwitchRow
          label={glassLabel}
          description={glassDescription}
          checked={glass}
          onCheckedChange={onGlassChange}
          disabled={disabled}
        />
      )}
    </div>
  )
}

interface LookSwatchProps {
  look: AppearanceLook
  scheme: string
  current?: string
}

function LookSwatch({ look, scheme, current }: LookSwatchProps) {
  return (
    <RadioGroupPrimitive.Item
      data-slot="appearance-look"
      value={look.id}
      title={look.name}
      className="grid min-w-0 gap-1.5 rounded-xl p-1.5 text-start disabled:opacity-45 data-[state=checked]:ring-2 data-[state=checked]:ring-primary"
    >
      <span
        {...lookAttributes(look.id)}
        aria-hidden
        data-slot="appearance-look-preview"
        className="relative block h-16 overflow-hidden rounded-lg bg-background inset-ring inset-ring-foreground/15"
      >
        <span className="absolute inset-y-0 start-0 w-[28%] bg-sidebar" />
        <span className="absolute start-[36%] top-3.5 h-2 w-[44%] rounded-sm bg-primary" />
        <span className="absolute start-[36%] bottom-3 size-3.5 rounded-full bg-agent" />
      </span>
      <span className="min-w-0 truncate px-0.5 text-xs font-medium" dir="auto">
        {look.name}
        {current && <span className="text-muted-foreground"> · {current}</span>}
        <span className="sr-only">{scheme}</span>
      </span>
    </RadioGroupPrimitive.Item>
  )
}

export { AppearancePanel }
