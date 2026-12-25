import { Code, MessageCircle } from "lucide-react"
import { cn } from "../../lib/utils"
import { SegmentedControl, SegmentedControlItem, type SegmentedControlProps } from "../segmented-control"

export type ShellMode = "everyday" | "develop"

export interface ModeSwitchLabels {
  modeLabel: string
  everydayLabel: string
  developLabel: string
}

export const modeSwitchLabels: ModeSwitchLabels = {
  modeLabel: "Mode",
  everydayLabel: "Phone and tasks",
  developLabel: "Develop",
}

export interface ModeSwitchProps
  extends
    Omit<SegmentedControlProps, "value" | "defaultValue" | "onValueChange" | "children" | "aria-label">,
    Partial<ModeSwitchLabels> {
  mode: ShellMode
  onModeChange: (mode: ShellMode) => void
}

function ModeSwitch({
  mode,
  onModeChange,
  modeLabel = modeSwitchLabels.modeLabel,
  everydayLabel = modeSwitchLabels.everydayLabel,
  developLabel = modeSwitchLabels.developLabel,
  className,
  ...props
}: ModeSwitchProps) {
  return (
    <SegmentedControl
      aria-label={modeLabel}
      value={mode}
      onValueChange={(next) => onModeChange(next === "develop" ? "develop" : "everyday")}
      className={cn("dark:[&_[role=radio]>span.absolute]:bg-foreground/14", className)}
      {...props}
    >
      <SegmentedControlItem value="everyday" aria-label={everydayLabel} title={everydayLabel} className="px-2">
        <MessageCircle aria-hidden />
      </SegmentedControlItem>
      <SegmentedControlItem value="develop" aria-label={developLabel} title={developLabel} className="px-2">
        <Code aria-hidden />
      </SegmentedControlItem>
    </SegmentedControl>
  )
}

export { ModeSwitch }
