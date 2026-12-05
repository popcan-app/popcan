import { Pause, Play } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { ratioOf } from "../meter"
import { formatDuration, plainBody, waveformBars } from "./comms-format"

export interface VoicemailPlayerProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  durationSeconds: number
  positionSeconds?: number
  peaks?: readonly number[]
  bars?: number
  playing?: boolean
  onPlayingChange?: (playing: boolean) => void
  loading?: boolean
  disabled?: boolean
  transcript?: string
  transcriptLabel?: string
  playLabel?: string
  pauseLabel?: string
  positionText?: (position: string, duration: string) => string
}

const noPeaks: readonly number[] = []

export function waveformPath(heights: readonly number[], offset: number): string {
  return heights
    .map((height, index) => {
      const bar = Math.max(1, Math.round(height * 28))
      return `M${(offset + index) * 3} ${(28 - bar) / 2}h2v${bar}h-2z`
    })
    .join("")
}

export interface VoicemailPlayerLabels {
  transcriptLabel: string
  playLabel: string
  pauseLabel: string
  positionText: (position: string, duration: string) => string
}

export const voicemailPlayerLabels: VoicemailPlayerLabels = {
  transcriptLabel: "Transcript",
  playLabel: "Play",
  pauseLabel: "Pause",
  positionText: (position, duration) => `${position} of ${duration}`,
}

function VoicemailPlayer({
  label,
  durationSeconds,
  positionSeconds = 0,
  peaks = noPeaks,
  bars = 48,
  playing = false,
  onPlayingChange,
  loading = false,
  disabled = false,
  transcript,
  transcriptLabel = voicemailPlayerLabels.transcriptLabel,
  playLabel = voicemailPlayerLabels.playLabel,
  pauseLabel = voicemailPlayerLabels.pauseLabel,
  positionText = voicemailPlayerLabels.positionText,
  className,
  ...props
}: VoicemailPlayerProps) {
  const transcriptId = useId()
  const heights = waveformBars(peaks, bars)
  const played = ratioOf(positionSeconds, durationSeconds)
  const playedBars = Math.round(played * heights.length)
  const duration = formatDuration(durationSeconds)
  const position = formatDuration(Math.min(positionSeconds, durationSeconds))
  const started = playing || positionSeconds > 0
  const text = transcript ? plainBody(transcript, 4000).text : ""
  return (
    <div
      data-slot="voicemail-player"
      data-state={playing ? "playing" : "paused"}
      role="group"
      aria-label={label}
      aria-describedby={text ? transcriptId : undefined}
      className={cn(
        "grid min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-2 rounded-xl bg-foreground/4 px-3 py-2.5",
        className,
      )}
      {...props}
    >
      <IconButton
        variant="primary"
        label={playing ? pauseLabel : playLabel}
        loading={loading}
        disabled={disabled}
        onClick={() => onPlayingChange?.(!playing)}
        className="squircle size-8 rounded-full"
      >
        {!loading && (playing ? <Pause aria-hidden /> : <Play aria-hidden className="ms-px" />)}
      </IconButton>
      <svg
        data-slot="voicemail-waveform"
        aria-hidden
        viewBox={`0 0 ${heights.length * 3} 28`}
        preserveAspectRatio="none"
        className="h-7 w-full min-w-0 rtl:-scale-x-100"
      >
        <path d={waveformPath(heights.slice(0, playedBars), 0)} className="fill-primary" />
        <path d={waveformPath(heights.slice(playedBars), playedBars)} className="fill-primary/45" />
      </svg>
      <span className="shrink-0 text-sm text-muted-foreground tabular-nums">
        <span aria-hidden>{started ? `${position} / ${duration}` : duration}</span>
        <span className="sr-only">{positionText(position, duration)}</span>
      </span>
      {text && (
        <p
          id={transcriptId}
          data-slot="voicemail-transcript"
          dir="auto"
          className="col-span-full min-w-0 text-xs leading-normal whitespace-pre-wrap [overflow-wrap:anywhere]"
        >
          <span className="text-muted-foreground">{`${transcriptLabel} · `}</span>
          {text}
        </p>
      )}
    </div>
  )
}

export { VoicemailPlayer }
