import { Bot, Delete, Grid3x3, Mic, MicOff, Pause, Phone, PhoneOff, Volume2 } from "lucide-react"
import { useId, useState, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Pill } from "../tag"
import { ContactAvatar } from "./contact-avatar"
import { formatDuration, previewText, sanitizeDial } from "./comms-format"

export const dialKeys = [
  { digit: "1", letters: "" },
  { digit: "2", letters: "ABC" },
  { digit: "3", letters: "DEF" },
  { digit: "4", letters: "GHI" },
  { digit: "5", letters: "JKL" },
  { digit: "6", letters: "MNO" },
  { digit: "7", letters: "PQRS" },
  { digit: "8", letters: "TUV" },
  { digit: "9", letters: "WXYZ" },
  { digit: "*", letters: "" },
  { digit: "0", letters: "+" },
  { digit: "#", letters: "" },
] as const

export type DialKey = (typeof dialKeys)[number]["digit"]

export interface DialpadProps extends Omit<ComponentProps<"div">, "children"> {
  onDigit: (digit: DialKey) => void
  disabled?: boolean
  label?: string
}

export interface DialpadLabels {
  label: string
}

export const dialpadLabels: DialpadLabels = { label: "Keypad" }

function Dialpad({ onDigit, disabled = false, label = dialpadLabels.label, className, ...props }: DialpadProps) {
  return (
    <div
      data-slot="dialpad"
      role="group"
      aria-label={label}
      className={cn("mx-auto grid w-full max-w-60 grid-cols-3 gap-2", className)}
      {...props}
    >
      {dialKeys.map((key) => (
        <Button
          key={key.digit}
          data-slot="dialpad-key"
          size="lg"
          disabled={disabled}
          onClick={() => onDigit(key.digit)}
          className="min-h-12 flex-col gap-0 rounded-full"
        >
          <span className="text-base font-semibold tabular-nums">{key.digit}</span>
          <span className={cn("text-2xs tracking-widest text-muted-foreground", !key.letters && "sr-only")}>
            {key.letters}
          </span>
        </Button>
      ))}
    </div>
  )
}

const icons = {
  mic: <Mic aria-hidden />,
  micOff: <MicOff aria-hidden />,
  hold: <Pause aria-hidden />,
  speaker: <Volume2 aria-hidden />,
  keypad: <Grid3x3 aria-hidden />,
}

export type CallStatus = "idle" | "ringing" | "connecting" | "active" | "held" | "ended"

export interface CallViewLabels {
  ringing: string
  connecting: string
  active: string
  held: string
  ended: string
  call: string
  answer: string
  decline: string
  hangUp: string
  mute: string
  hold: string
  speaker: string
  keypad: string
  number: string
  erase: string
}

export const callViewLabels: CallViewLabels = {
  ringing: "Incoming call",
  connecting: "Calling…",
  active: "On call",
  held: "On hold",
  ended: "Call ended",
  call: "Call",
  answer: "Answer",
  decline: "Decline",
  hangUp: "Hang up",
  mute: "Mute",
  hold: "Hold",
  speaker: "Speaker",
  keypad: "Keypad",
  number: "Number",
  erase: "Delete last digit",
}

export interface CallViewProps extends Omit<ComponentProps<"section">, "children"> {
  status: CallStatus
  name?: string
  number?: string
  line?: ReactNode
  elapsedSeconds?: number
  agentLabel?: string
  dialValue?: string
  onDialValueChange?: (value: string) => void
  onCall?: () => void
  onAnswer?: () => void
  onDecline?: () => void
  onHangUp?: () => void
  onDigit?: (digit: DialKey) => void
  muted?: boolean
  onMutedChange?: (muted: boolean) => void
  speaker?: boolean
  onSpeakerChange?: (speaker: boolean) => void
  onHeldChange?: (held: boolean) => void
  labels?: Partial<CallViewLabels>
}

interface ToggleProps {
  icon: ReactNode
  label: string
  pressed: boolean
  disabled?: boolean
  onToggle?: (next: boolean) => void
}

function CallToggle({ icon, label, pressed, disabled, onToggle }: ToggleProps) {
  return (
    <Button
      data-slot="call-view-toggle"
      variant={pressed ? "primary" : "secondary"}
      aria-pressed={pressed}
      disabled={disabled || !onToggle}
      onClick={() => onToggle?.(!pressed)}
      className="min-h-16 w-full flex-col gap-1 rounded-2xl px-2 py-2 text-xs [&_svg]:size-5"
    >
      {icon}
      <span className="max-w-full truncate">{label}</span>
    </Button>
  )
}

function statusText(status: CallStatus, labels: CallViewLabels): string {
  return status === "idle" ? "" : labels[status]
}

function CallView({
  status,
  name,
  number,
  line,
  elapsedSeconds = 0,
  agentLabel,
  dialValue = "",
  onDialValueChange,
  onCall,
  onAnswer,
  onDecline,
  onHangUp,
  onDigit,
  muted = false,
  onMutedChange,
  speaker = false,
  onSpeakerChange,
  onHeldChange,
  labels: labelOverrides,
  className,
  ...props
}: CallViewProps) {
  const labels = { ...callViewLabels, ...labelOverrides }
  const [keypad, setKeypad] = useState(false)
  const dialId = useId()
  const shownName = name ? previewText(name, 200) : ""
  const shownNumber = number ? previewText(number, 64) : ""
  const title = shownName || shownNumber
  const elapsed = formatDuration(elapsedSeconds)
  const live = status === "active" || status === "held"
  const dial = sanitizeDial(dialValue)

  const pressDigit = (digit: DialKey) => {
    onDigit?.(digit)
    if (status === "idle") onDialValueChange?.(sanitizeDial(dial + digit))
  }

  return (
    <section
      data-slot="call-view"
      data-status={status}
      aria-label={title || labels.call}
      className={cn("mx-auto grid w-full max-w-80 min-w-0 justify-items-center gap-4 p-4 text-center", className)}
      {...props}
    >
      {status === "idle" ? (
        <div data-slot="call-view-dial" className="flex w-full min-w-0 items-center gap-1">
          <label className="sr-only" htmlFor={dialId}>
            {labels.number}
          </label>
          <input
            id={dialId}
            type="tel"
            inputMode="tel"
            autoComplete="off"
            value={dial}
            onChange={(event) => onDialValueChange?.(sanitizeDial(event.target.value))}
            className="min-h-10 w-full min-w-0 bg-transparent text-center text-base font-semibold tracking-wider tabular-nums outline-hidden focus-visible:rounded-md focus-visible:ring-2 focus-visible:ring-ring"
            dir="ltr"
          />
          <IconButton
            label={labels.erase}
            disabled={dial.length === 0 || !onDialValueChange}
            onClick={() => onDialValueChange?.(dial.slice(0, -1))}
          >
            <Delete aria-hidden className="rtl:-scale-x-100" />
          </IconButton>
        </div>
      ) : (
        <div className="grid min-w-0 justify-items-center gap-1.5">
          <ContactAvatar name={shownName || title} seed={shownNumber || title} size="xl" />
          <h2 dir="auto" title={title} className="max-w-full min-w-0 truncate text-base font-semibold">
            {title}
          </h2>
          {shownName && shownNumber && (
            <span dir="ltr" className="max-w-full min-w-0 truncate font-mono text-xs text-muted-foreground">
              {shownNumber}
            </span>
          )}
          {line}
        </div>
      )}
      <div
        className={cn(
          "flex min-h-5 min-w-0 flex-wrap items-center justify-center gap-1.5",
          status === "idle" && "sr-only",
        )}
      >
        <p data-slot="call-view-status" aria-live="polite" className="min-w-0 text-sm text-muted-foreground">
          {statusText(status, labels)}
        </p>
        {live && (
          <span data-slot="call-view-elapsed" role="timer" className="text-sm font-medium tabular-nums">
            {elapsed}
          </span>
        )}
      </div>
      {agentLabel && status !== "idle" && status !== "ended" && (
        <Pill data-slot="call-view-agent" tone="agent">
          <Bot aria-hidden />
          <span className="min-w-0 truncate" dir="auto">
            {agentLabel}
          </span>
        </Pill>
      )}
      {live && (
        <div data-slot="call-view-controls" className="grid w-full grid-cols-4 gap-2">
          <CallToggle
            icon={muted ? icons.micOff : icons.mic}
            label={labels.mute}
            pressed={muted}
            onToggle={onMutedChange}
          />
          <CallToggle icon={icons.hold} label={labels.hold} pressed={status === "held"} onToggle={onHeldChange} />
          <CallToggle icon={icons.speaker} label={labels.speaker} pressed={speaker} onToggle={onSpeakerChange} />
          <CallToggle
            icon={icons.keypad}
            label={labels.keypad}
            pressed={keypad}
            disabled={!onDigit}
            onToggle={setKeypad}
          />
        </div>
      )}
      {(status === "idle" || (live && keypad)) && (
        <Dialpad label={labels.keypad} onDigit={pressDigit} disabled={status === "held"} />
      )}
      <div className="flex w-full min-w-0 flex-wrap justify-center gap-3">
        {status === "idle" && (
          <Button variant="primary" size="lg" disabled={!onCall || dial.length === 0} onClick={onCall}>
            <Phone aria-hidden />
            {labels.call}
          </Button>
        )}
        {status === "ringing" && (
          <>
            <Button variant="danger" size="lg" disabled={!onDecline} onClick={onDecline}>
              <PhoneOff aria-hidden />
              {labels.decline}
            </Button>
            <Button variant="primary" size="lg" disabled={!onAnswer} onClick={onAnswer}>
              <Phone aria-hidden />
              {labels.answer}
            </Button>
          </>
        )}
        {(status === "connecting" || live) && (
          <Button data-slot="call-view-hang-up" variant="danger" size="lg" disabled={!onHangUp} onClick={onHangUp}>
            <PhoneOff aria-hidden />
            {labels.hangUp}
          </Button>
        )}
      </div>
    </section>
  )
}

export { CallView, Dialpad }
