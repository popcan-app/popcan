import { Mic, Square } from "lucide-react"
import { useRef, type ComponentProps, type KeyboardEvent } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"

export type VoiceMode = "pushToTalk" | "conversation"
export type VoiceState = "idle" | "listening" | "thinking" | "speaking" | "error"

export interface VoiceControlLabels {
  label: string
  talk: string
  pushToTalkHint: string
  conversationHint: string
  stop: string
  mode: string
  modes: Record<VoiceMode, string>
  states: Record<Exclude<VoiceState, "error">, string>
  error: string
  transcript: string
}

export const voiceControlLabels: VoiceControlLabels = {
  label: "Voice",
  talk: "Talk",
  pushToTalkHint: "Hold to talk, or press once to start and again to send",
  conversationHint: "Press to start listening, press again to stop",
  stop: "Stop",
  mode: "How you talk",
  modes: { pushToTalk: "Push to talk", conversation: "Conversation" },
  states: { idle: "Not listening", listening: "Listening", thinking: "Working on it", speaking: "Speaking" },
  error: "Voice stopped",
  transcript: "What you said",
}

export interface VoiceControlProps extends Omit<ComponentProps<"div">, "children"> {
  mode: VoiceMode
  state: VoiceState
  transcript?: string
  error?: string
  level?: number
  shortcut?: string
  disabled?: boolean
  onStart: () => void
  onEnd?: () => void
  onStop: () => void
  onModeChange?: (mode: VoiceMode) => void
  labels?: Partial<VoiceControlLabels>
}

const bars = [
  { id: "a", weight: 0.35 },
  { id: "b", weight: 0.7 },
  { id: "c", weight: 1 },
  { id: "d", weight: 0.7 },
  { id: "e", weight: 0.35 },
]

function VoiceControl({
  mode,
  state,
  transcript,
  error,
  level = 0,
  shortcut,
  disabled = false,
  onStart,
  onEnd,
  onStop,
  onModeChange,
  labels,
  className,
  ...props
}: VoiceControlProps) {
  const l = { ...voiceControlLabels, ...labels }
  const holding = useRef(false)
  const swallowClick = useRef(false)
  const listening = state === "listening"
  const busy = state === "listening" || state === "thinking" || state === "speaking"
  const begin = () => {
    if (holding.current) return
    holding.current = true
    swallowClick.current = true
    onStart()
  }
  const finish = () => {
    if (!holding.current) return
    holding.current = false
    setTimeout(() => {
      swallowClick.current = false
    }, 0)
    ;(onEnd ?? onStop)()
  }
  const hold = mode === "pushToTalk"
  const status = state === "error" ? (error ?? l.error) : l.states[state]
  return (
    <div
      data-slot="voice-control"
      data-state={state}
      role="group"
      aria-label={l.label}
      className={cn(
        "flex max-w-full min-w-0 flex-wrap items-center gap-x-3 gap-y-2 rounded-xl bg-surface px-3 py-2 inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <Button
        data-slot="voice-control-talk"
        variant={listening ? "primary" : "secondary"}
        size="lg"
        disabled={disabled}
        aria-pressed={listening}
        aria-keyshortcuts={shortcut}
        aria-description={hold ? l.pushToTalkHint : l.conversationHint}
        title={shortcut ? `${l.talk} (${shortcut})` : l.talk}
        onPointerDown={(event) => {
          if (!hold || event.button !== 0) return
          begin()
        }}
        onPointerUp={() => hold && finish()}
        onPointerCancel={() => hold && finish()}
        onPointerLeave={() => hold && finish()}
        onKeyDown={(event: KeyboardEvent) => {
          if (!hold || (event.key !== " " && event.key !== "Enter")) return
          event.preventDefault()
          if (!event.repeat) begin()
        }}
        onKeyUp={(event: KeyboardEvent) => {
          if (!hold || (event.key !== " " && event.key !== "Enter")) return
          event.preventDefault()
          finish()
        }}
        onClick={() => {
          if (swallowClick.current) {
            swallowClick.current = false
            return
          }
          if (hold) {
            if (!listening) onStart()
            else if (onEnd) onEnd()
            else onStop()
            return
          }
          if (busy) onStop()
          else onStart()
        }}
      >
        <Mic aria-hidden />
        {l.talk}
      </Button>
      <span data-slot="voice-control-status" role="status" className="flex min-w-0 items-center gap-2 text-sm">
        {listening && (
          <span aria-hidden data-slot="voice-control-level" className="flex h-4 items-center gap-0.5">
            {bars.map(({ id, weight }) => (
              <span
                key={id}
                className="w-1 rounded-full bg-primary"
                style={{ height: `${Math.max(0.2, Math.min(1, level) * weight) * 100}%` }}
              />
            ))}
          </span>
        )}
        <span className={cn("min-w-0 truncate", state === "error" ? "text-danger" : "text-muted-foreground")}>
          {status}
        </span>
      </span>
      {transcript && (
        <p data-slot="voice-control-transcript" className="min-w-0 flex-1 basis-48 text-sm [overflow-wrap:anywhere]">
          <span className="sr-only">{l.transcript}: </span>
          <span dir="auto">{transcript}</span>
        </p>
      )}
      {busy && (
        <Button data-slot="voice-control-stop" variant="ghost" onClick={onStop}>
          <Square aria-hidden />
          {l.stop}
        </Button>
      )}
      {onModeChange && (
        <SegmentedControl
          aria-label={l.mode}
          value={mode}
          onValueChange={(next) => onModeChange(next === "conversation" ? "conversation" : "pushToTalk")}
          className="ms-auto"
        >
          <SegmentedControlItem value="pushToTalk">{l.modes.pushToTalk}</SegmentedControlItem>
          <SegmentedControlItem value="conversation">{l.modes.conversation}</SegmentedControlItem>
        </SegmentedControl>
      )}
    </div>
  )
}

export { VoiceControl }
