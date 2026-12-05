import {
  Camera,
  ChevronLeft,
  Circle,
  ClipboardCopy,
  ClipboardPaste,
  Ellipsis,
  Minus,
  Plus,
  Power,
  RotateCw,
  Square,
  Volume2,
  VolumeX,
} from "lucide-react"
import { Toolbar as ToolbarPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "../dropdown-menu"
import {
  type DisabledReasons,
  disabledReason,
  type KeyboardMode,
  labelFor,
  type StageControlId,
  stageControlsLabels,
} from "./stage-controls-state"

export interface StageControlsProps extends Omit<ComponentProps<"div">, "children" | "dir"> {
  label?: string
  dir?: "ltr" | "rtl"
  onBack?: () => void
  onHome?: () => void
  onRecents?: () => void
  sound?: boolean
  onSoundChange?: (sound: boolean) => void
  onVolumeUp?: () => void
  onVolumeDown?: () => void
  onPower?: () => void
  onRotate?: () => void
  keyboardMode?: KeyboardMode
  onKeyboardModeChange?: (mode: KeyboardMode) => void
  onClipboardPaste?: () => void
  onClipboardCopy?: () => void
  onScreenshot?: () => void
  fullscreen?: boolean
  onFullscreenChange?: (fullscreen: boolean) => void
  disabledReason?: string
  disabledReasons?: DisabledReasons
  labels?: Partial<Record<StageControlId, string>>
}

interface Resolved {
  label: string
  reason: string | undefined
}

interface DockButtonProps extends Omit<ComponentProps<"button">, "children"> {
  control: Resolved
  pressed?: boolean
  children: ReactNode
}

function DockButton({ control, pressed, children, ...props }: DockButtonProps) {
  const off = control.reason !== undefined
  return (
    <ToolbarPrimitive.Button {...props} asChild disabled={off}>
      <IconButton
        label={control.label}
        title={control.reason ? `${control.label}: ${control.reason}` : control.label}
        aria-description={control.reason || undefined}
        aria-pressed={pressed}
        disabled={off}
        className="text-foreground aria-pressed:text-foreground"
      >
        {children}
      </IconButton>
    </ToolbarPrimitive.Button>
  )
}

function ItemLabel({ control }: { control: Resolved }) {
  return (
    <span className="grid min-w-0 flex-1">
      <span className="truncate" dir="auto" title={control.label}>
        {control.label}
      </span>
      {control.reason && (
        <span className="text-2xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
          {control.reason}
        </span>
      )}
    </span>
  )
}

function keepOpen(action: (() => void) | undefined) {
  return (event: Event) => {
    event.preventDefault()
    action?.()
  }
}

function StageControls({
  label = stageControlsLabels.label,
  dir,
  onBack,
  onHome,
  onRecents,
  sound = true,
  onSoundChange,
  onVolumeUp,
  onVolumeDown,
  onPower,
  onRotate,
  keyboardMode = "device",
  onKeyboardModeChange,
  onClipboardPaste,
  onClipboardCopy,
  onScreenshot,
  fullscreen = false,
  onFullscreenChange,
  disabledReason: allReason,
  disabledReasons,
  labels,
  className,
  ...props
}: StageControlsProps) {
  const resolve = (id: StageControlId, handled: boolean): Resolved => ({
    label: labelFor(id, labels),
    reason: disabledReason(id, disabledReasons, allReason, handled),
  })
  const handlers = [
    onVolumeUp,
    onVolumeDown,
    onPower,
    onRotate,
    onKeyboardModeChange,
    onClipboardPaste,
    onClipboardCopy,
    onScreenshot,
    onFullscreenChange,
  ]
  const more = resolve(
    "more",
    handlers.some((handler) => handler !== undefined),
  )
  const volumeUp = resolve("volumeUp", Boolean(onVolumeUp))
  const volumeDown = resolve("volumeDown", Boolean(onVolumeDown))
  const power = resolve("power", Boolean(onPower))
  const rotate = resolve("rotate", Boolean(onRotate))
  const keys = resolve("keyboard", Boolean(onKeyboardModeChange))
  const paste = resolve("clipboardPaste", Boolean(onClipboardPaste))
  const copy = resolve("clipboardCopy", Boolean(onClipboardCopy))
  const shot = resolve("screenshot", Boolean(onScreenshot))
  const full = resolve("fullscreen", Boolean(onFullscreenChange))

  return (
    <ToolbarPrimitive.Root
      data-slot="stage-controls"
      aria-label={label}
      dir={dir}
      className={cn(
        "squircle flex max-w-full min-w-0 flex-wrap items-center justify-center gap-0.5 rounded-2xl bg-glass p-1 text-foreground shadow-float backdrop-blur-glass inset-ring inset-ring-stage-foreground/12",
        className,
      )}
      {...props}
    >
      <DockButton control={resolve("back", Boolean(onBack))} onClick={onBack}>
        <ChevronLeft aria-hidden className="rtl:rotate-180" />
      </DockButton>
      <DockButton control={resolve("home", Boolean(onHome))} onClick={onHome}>
        <Circle aria-hidden />
      </DockButton>
      <DockButton control={resolve("recents", Boolean(onRecents))} onClick={onRecents}>
        <Square aria-hidden />
      </DockButton>
      <ToolbarPrimitive.Separator data-slot="stage-controls-separator" className="mx-1 h-4.5 w-px bg-border" />
      <DockButton
        control={resolve("sound", Boolean(onSoundChange))}
        pressed={sound}
        onClick={() => onSoundChange?.(!sound)}
      >
        {sound ? <Volume2 aria-hidden /> : <VolumeX aria-hidden />}
      </DockButton>
      <DropdownMenu dir={dir}>
        <DropdownMenuTrigger asChild>
          <DockButton control={more}>
            <Ellipsis aria-hidden />
          </DockButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent data-slot="stage-controls-menu" side="top" align="end">
          <DropdownMenuItem disabled={volumeUp.reason !== undefined} onSelect={keepOpen(onVolumeUp)}>
            <Plus aria-hidden />
            <ItemLabel control={volumeUp} />
          </DropdownMenuItem>
          <DropdownMenuItem disabled={volumeDown.reason !== undefined} onSelect={keepOpen(onVolumeDown)}>
            <Minus aria-hidden />
            <ItemLabel control={volumeDown} />
          </DropdownMenuItem>
          <DropdownMenuItem disabled={power.reason !== undefined} onSelect={onPower}>
            <Power aria-hidden />
            <ItemLabel control={power} />
          </DropdownMenuItem>
          <DropdownMenuItem disabled={rotate.reason !== undefined} onSelect={onRotate}>
            <RotateCw aria-hidden />
            <ItemLabel control={rotate} />
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuCheckboxItem
            checked={keyboardMode === "passthrough"}
            disabled={keys.reason !== undefined}
            onCheckedChange={(checked) => onKeyboardModeChange?.(checked ? "passthrough" : "device")}
          >
            <ItemLabel control={keys} />
          </DropdownMenuCheckboxItem>
          <DropdownMenuItem disabled={paste.reason !== undefined} onSelect={onClipboardPaste}>
            <ClipboardPaste aria-hidden />
            <ItemLabel control={paste} />
          </DropdownMenuItem>
          <DropdownMenuItem disabled={copy.reason !== undefined} onSelect={onClipboardCopy}>
            <ClipboardCopy aria-hidden />
            <ItemLabel control={copy} />
          </DropdownMenuItem>
          <DropdownMenuItem disabled={shot.reason !== undefined} onSelect={onScreenshot}>
            <Camera aria-hidden />
            <ItemLabel control={shot} />
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuCheckboxItem
            checked={fullscreen}
            disabled={full.reason !== undefined}
            onCheckedChange={(checked) => onFullscreenChange?.(checked)}
          >
            <ItemLabel control={full} />
          </DropdownMenuCheckboxItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </ToolbarPrimitive.Root>
  )
}

export { StageControls }
