import { Bot, Code, Trash2 } from "lucide-react"
import type { ReactNode } from "react"
import {
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
} from "../dropdown-menu"
import { MoreMenu, type MoreMenuProps } from "../more-menu"
import { shownTone, type WidgetAccent, type WidgetTone } from "./accent"
import type { WidgetSize } from "./widget-card"

export interface WidgetLookMenuLabels {
  menuLabel: (title: string) => string
  sizeLabel: string
  toneLabel: string
  sizeLabels: Record<WidgetSize, string>
  toneLabels: Record<WidgetTone, string>
  askLabel: string
  openSkillLabel: string
  removeLabel: string
}

export const widgetLookMenuLabels: WidgetLookMenuLabels = {
  menuLabel: (title) => `Menu for ${title}`,
  sizeLabel: "Size",
  toneLabel: "Look",
  sizeLabels: { s: "Small", m: "Medium", l: "Large", w: "Wide" },
  toneLabels: { plain: "Plain", tint: "Tinted", solid: "Solid" },
  askLabel: "Ask the agent to change it",
  openSkillLabel: "Open the skill",
  removeLabel: "Remove",
}

export const widgetLookSizes: readonly WidgetSize[] = ["s", "m", "l", "w"]
export const widgetLookTones: readonly WidgetTone[] = ["plain", "tint", "solid"]

export interface WidgetLookMenuProps extends Omit<MoreMenuProps, "label" | "items" | "children" | "size"> {
  title: string
  size: WidgetSize
  tone: WidgetTone
  accent?: WidgetAccent
  sizes?: readonly WidgetSize[]
  tones?: readonly WidgetTone[]
  onSizeChange: (size: WidgetSize) => void
  onToneChange: (tone: WidgetTone) => void
  onAsk?: () => void
  onOpenSkill?: () => void
  onRemove?: () => void
  menuLabel?: (title: string) => string
  sizeLabel?: string
  toneLabel?: string
  sizeLabels?: Partial<Record<WidgetSize, string>>
  toneLabels?: Partial<Record<WidgetTone, string>>
  askLabel?: string
  openSkillLabel?: string
  removeLabel?: string
  children?: ReactNode
}

function pick<T extends string>(list: readonly T[], value: string): T | undefined {
  return list.find((item) => item === value)
}

function WidgetLookMenu({
  title,
  size,
  tone,
  accent = "primary",
  sizes = widgetLookSizes,
  tones = widgetLookTones,
  onSizeChange,
  onToneChange,
  onAsk,
  onOpenSkill,
  onRemove,
  menuLabel = widgetLookMenuLabels.menuLabel,
  sizeLabel = widgetLookMenuLabels.sizeLabel,
  toneLabel = widgetLookMenuLabels.toneLabel,
  sizeLabels,
  toneLabels,
  askLabel = widgetLookMenuLabels.askLabel,
  openSkillLabel = widgetLookMenuLabels.openSkillLabel,
  removeLabel = widgetLookMenuLabels.removeLabel,
  variant = "quiet",
  children,
  ...props
}: WidgetLookMenuProps) {
  const shownTones = tones.filter((item) => shownTone(item, accent) === item)
  const actions = Boolean(onAsk || onOpenSkill || children)
  return (
    <MoreMenu data-slot="widget-look-menu" label={menuLabel(title)} variant={variant} {...props}>
      {sizes.length > 0 && (
        <>
          <DropdownMenuLabel>{sizeLabel}</DropdownMenuLabel>
          <DropdownMenuRadioGroup
            value={size}
            onValueChange={(value) => {
              const next = pick(sizes, value)
              if (next) onSizeChange(next)
            }}
          >
            {sizes.map((item) => (
              <DropdownMenuRadioItem key={item} value={item}>
                {sizeLabels?.[item] ?? widgetLookMenuLabels.sizeLabels[item]}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </>
      )}
      {shownTones.length > 0 && (
        <>
          {sizes.length > 0 && <DropdownMenuSeparator />}
          <DropdownMenuLabel>{toneLabel}</DropdownMenuLabel>
          <DropdownMenuRadioGroup
            value={shownTone(tone, accent)}
            onValueChange={(value) => {
              const next = pick(shownTones, value)
              if (next) onToneChange(next)
            }}
          >
            {shownTones.map((item) => (
              <DropdownMenuRadioItem key={item} value={item}>
                {toneLabels?.[item] ?? widgetLookMenuLabels.toneLabels[item]}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </>
      )}
      {actions && <DropdownMenuSeparator />}
      {onAsk && (
        <DropdownMenuItem onSelect={onAsk}>
          <Bot aria-hidden />
          {askLabel}
        </DropdownMenuItem>
      )}
      {onOpenSkill && (
        <DropdownMenuItem onSelect={onOpenSkill}>
          <Code aria-hidden />
          {openSkillLabel}
        </DropdownMenuItem>
      )}
      {children}
      {onRemove && (
        <>
          <DropdownMenuSeparator />
          <DropdownMenuItem tone="danger" onSelect={onRemove}>
            <Trash2 aria-hidden />
            {removeLabel}
          </DropdownMenuItem>
        </>
      )}
    </MoreMenu>
  )
}

export { WidgetLookMenu }
