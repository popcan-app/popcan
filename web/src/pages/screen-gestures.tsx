import { Button, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@popcan/ui"
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Hand,
  Maximize,
  MoveHorizontal,
} from "lucide-react"
import { useId, type ReactNode } from "react"
import { settingsPut } from "../api/api.gen"
import { t } from "../i18n"
import type { DeviceStream } from "../lib/device-stream"
import { gestureInput, type Gesture } from "../lib/gestures"
import { fullResolution } from "../lib/prefs"
import { useShellStatus } from "../shell/status"

const scrolls: readonly (readonly [Gesture, ReactNode])[] = [
  ["scrollUp", <ChevronUp key="u" aria-hidden />],
  ["scrollDown", <ChevronDown key="d" aria-hidden />],
  ["scrollLeft", <ChevronLeft key="l" aria-hidden />],
  ["scrollRight", <ChevronRight key="r" aria-hidden />],
]

const swipes: readonly (readonly [Gesture, ReactNode])[] = [
  ["swipeUp", <ArrowUp key="u" aria-hidden />],
  ["swipeDown", <ArrowDown key="d" aria-hidden />],
  ["swipeLeft", <ArrowLeft key="l" aria-hidden />],
  ["swipeRight", <ArrowRight key="r" aria-hidden />],
]

export function ScreenGestures({
  stream,
  disabled,
  onInput,
}: {
  stream: DeviceStream
  disabled?: boolean
  onInput?: () => void
}) {
  const shell = useShellStatus()
  const full = fullResolution(shell.data?.prefs)
  const whereId = useId()
  const size = stream.size
  const off = disabled || !size || stream.status !== "live"
  const send = (g: Gesture) => {
    const input = size ? gestureInput(g, size) : null
    if (!input) return
    stream.send(input)
    onInput?.()
  }
  return (
    <div
      role="group"
      aria-label={t("a11y.gestures.label")}
      className="flex max-w-full min-w-0 flex-wrap items-center justify-center gap-1"
    >
      {scrolls.map(([g, icon]) => (
        <Button key={g} size="sm" variant="flat" disabled={off} aria-describedby={whereId} onClick={() => send(g)}>
          {icon}
          {t(`a11y.gestures.${g}`)}
        </Button>
      ))}
      <Button size="sm" variant="flat" disabled={off} aria-describedby={whereId} onClick={() => send("longPress")}>
        <Hand aria-hidden />
        {t("a11y.gestures.longPress")}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm" variant="flat" disabled={off} aria-describedby={whereId}>
            <MoveHorizontal aria-hidden />
            {t("a11y.gestures.swipe")}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="center">
          {swipes.map(([g, icon]) => (
            <DropdownMenuItem key={g} onSelect={() => send(g)}>
              {icon}
              {t(`a11y.gestures.${g}`)}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        size="sm"
        variant="quiet"
        aria-pressed={full}
        disabled={!shell.data}
        onClick={() =>
          void settingsPut({ key: "a11y.fullResolution" }, { value: full ? "false" : "true" }).then(shell.reload)
        }
      >
        <Maximize aria-hidden />
        {t("a11y.video.fullResolution")}
      </Button>
      <p id={whereId} className="w-full text-center text-xs text-muted-foreground">
        {t("a11y.gestures.where")}
      </p>
    </div>
  )
}
