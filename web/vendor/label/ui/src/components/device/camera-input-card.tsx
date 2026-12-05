import { Camera, CameraOff, CircleAlert, FileImage, FileVideo, ShieldAlert, Tv } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { RadioGroup, RadioGroupItem } from "../radio-group"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { StatusDot, type Status } from "../status-dot"

export const cameraInputModes = ["test-card", "none", "file", "live"] as const

export type CameraInputMode = (typeof cameraInputModes)[number]

export type CameraInputStatus = "active" | "idle" | "error" | "denied"

export type CameraFileKind = "image" | "video"

export interface CameraOption {
  id: string
  label: string
}

export interface CameraInputLabels {
  title: string
  camera: string
  mode: string
  modes: Record<CameraInputMode, string>
  modeDescriptions: Record<CameraInputMode, string>
  statuses: Record<CameraInputStatus, string>
  denied: string
  error: string
  noFile: string
  noPicture: string
  idle: string
  chooseFile: string
  replaceFile: string
  start: string
  stop: string
  needsFile: string
}

export const defaultCameraInputLabels: CameraInputLabels = {
  title: "Camera input",
  camera: "Camera",
  mode: "Picture source",
  modes: { "test-card": "Test card", none: "No picture", file: "File", live: "Your camera" },
  modeDescriptions: {
    "test-card": "Colour bars the apps can scan",
    none: "Apps see a black frame",
    file: "An image or video you choose",
    live: "The camera of this browser",
  },
  statuses: { active: "Active", idle: "Idle", error: "Error", denied: "Permission denied" },
  denied: "The browser blocked the camera. Allow it in the site settings, then start again.",
  error: "The camera input stopped.",
  noFile: "No file chosen",
  noPicture: "Apps see a black frame",
  idle: "Not sending a picture",
  chooseFile: "Choose file",
  replaceFile: "Replace file",
  start: "Start",
  stop: "Stop",
  needsFile: "Choose a file first",
}

export const defaultCameras: readonly CameraOption[] = [
  { id: "front", label: "Front" },
  { id: "back", label: "Back" },
]

export interface CameraInputCardProps extends Omit<ComponentProps<"section">, "children"> {
  mode: CameraInputMode
  onModeChange: (mode: CameraInputMode) => void
  status: CameraInputStatus
  errorReason?: string
  cameras?: readonly CameraOption[]
  camera?: string
  onCameraChange?: (id: string) => void
  fileName?: string
  fileKind?: CameraFileKind
  onChooseFile?: () => void
  preview?: ReactNode
  onStart?: () => void
  onStop?: () => void
  pending?: boolean
  disabledReason?: string
  labels?: Partial<CameraInputLabels>
}

const statusDots: Record<CameraInputStatus, Status> = {
  active: "ok",
  idle: "off",
  error: "error",
  denied: "warn",
}

const modeIcons: Record<CameraInputMode, ReactNode> = {
  "test-card": <Tv aria-hidden />,
  none: <CameraOff aria-hidden />,
  file: <FileImage aria-hidden />,
  live: <Camera aria-hidden />,
}

const fileIcons: Record<CameraFileKind, ReactNode> = {
  image: <FileImage aria-hidden />,
  video: <FileVideo aria-hidden />,
}

const bars = ["bg-foreground", "bg-warn", "bg-brand", "bg-ok", "bg-agent", "bg-danger", "bg-primary"] as const

function isMode(value: string): value is CameraInputMode {
  return cameraInputModes.some((mode) => mode === value)
}

function TestCard() {
  return (
    <span aria-hidden data-slot="camera-input-test-card" className="flex size-full">
      {bars.map((bar) => (
        <span key={bar} className={cn("h-full flex-1", bar)} />
      ))}
    </span>
  )
}

function Placeholder({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <span className="grid size-full place-content-center justify-items-center gap-1.5 p-3 text-center text-xs text-stage-foreground/70 [&_svg]:size-5">
      {icon}
      <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
        {children}
      </span>
    </span>
  )
}

function CameraInputCard({
  mode,
  onModeChange,
  status,
  errorReason,
  cameras = defaultCameras,
  camera,
  onCameraChange,
  fileName,
  fileKind = "image",
  onChooseFile,
  preview,
  onStart,
  onStop,
  pending = false,
  disabledReason,
  labels: labelOverrides,
  className,
  ...props
}: CameraInputCardProps) {
  const labels = { ...defaultCameraInputLabels, ...labelOverrides }
  const baseId = useId()
  const disabled = Boolean(disabledReason)
  const active = status === "active"
  const problem = status === "error" || status === "denied"
  const needsFile = mode === "file" && !fileName
  const fileIcon = fileIcons[fileKind]
  const reasonId = disabledReason ? `${baseId}-reason` : undefined
  const describedBy = problem ? `${baseId}-problem` : undefined
  const startDescribedBy = [reasonId ?? "", needsFile ? `${baseId}-needs` : ""].filter(Boolean).join(" ")

  const shown = (() => {
    if (preview && (active || mode === "file")) return preview
    if (mode === "test-card") return <TestCard />
    if (mode === "none") return <Placeholder icon={modeIcons.none}>{labels.noPicture}</Placeholder>
    if (mode === "file") return <Placeholder icon={fileIcon}>{fileName ?? labels.noFile}</Placeholder>
    return <Placeholder icon={modeIcons.live}>{labels.idle}</Placeholder>
  })()

  return (
    <section
      data-slot="camera-input-card"
      data-mode={mode}
      data-status={status}
      aria-labelledby={`${baseId}-title`}
      aria-describedby={describedBy}
      className={cn("grid min-w-0 gap-3 rounded-lg border border-border bg-surface p-3", className)}
      {...props}
    >
      <header className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <h3 id={`${baseId}-title`} className="m-0 min-w-0 flex-1 truncate text-sm font-semibold">
          {labels.title}
        </h3>
        <span
          role="status"
          data-slot="camera-input-status"
          className="inline-flex max-w-full min-w-0 items-center gap-1.5 text-xs text-muted-foreground"
        >
          <StatusDot status={statusDots[status]} label={null} />
          <span className="min-w-0 truncate">{labels.statuses[status]}</span>
        </span>
      </header>

      <div
        data-slot="camera-input-preview"
        className="relative grid aspect-video min-w-0 overflow-hidden rounded-md bg-stage"
      >
        {shown}
      </div>

      {problem && (
        <p
          id={`${baseId}-problem`}
          role="alert"
          data-slot="camera-input-problem"
          className={cn(
            "flex min-w-0 items-start gap-1.5 rounded-lg p-2.5 text-xs [overflow-wrap:anywhere]",
            status === "denied" ? "bg-warn-soft text-warn" : "bg-danger-soft text-danger",
          )}
        >
          {status === "denied" ? (
            <ShieldAlert aria-hidden className="mt-px size-3.5 shrink-0" />
          ) : (
            <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
          )}
          <span className="min-w-0" dir="auto">
            {status === "denied" ? labels.denied : (errorReason ?? labels.error)}
          </span>
        </p>
      )}

      {onCameraChange && cameras.length > 1 && (
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-2.5 gap-y-1">
          <span id={`${baseId}-camera`} className="min-w-0 truncate text-sm text-muted-foreground">
            {labels.camera}
          </span>
          <SegmentedControl
            aria-labelledby={`${baseId}-camera`}
            value={camera ?? cameras[0]?.id ?? ""}
            disabled={disabled}
            aria-describedby={reasonId}
            onValueChange={onCameraChange}
          >
            {cameras.map((option) => (
              <SegmentedControlItem key={option.id} value={option.id}>
                {option.label}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        </div>
      )}

      <div className="grid min-w-0 gap-1.5">
        <span id={`${baseId}-mode`} className="min-w-0 truncate text-sm text-muted-foreground">
          {labels.mode}
        </span>
        <RadioGroup
          variant="row"
          aria-labelledby={`${baseId}-mode`}
          value={mode}
          disabled={disabled}
          aria-describedby={reasonId}
          onValueChange={(value) => {
            if (isMode(value)) onModeChange(value)
          }}
          className="overflow-hidden rounded-md border border-border"
        >
          {cameraInputModes.map((option) => (
            <RadioGroupItem
              key={option}
              value={option}
              icon={modeIcons[option]}
              label={labels.modes[option]}
              description={labels.modeDescriptions[option]}
            />
          ))}
        </RadioGroup>
      </div>

      {(mode !== "none" || disabledReason || (active && onStop)) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {mode === "file" && onChooseFile && (
            <Button
              size="sm"
              disabled={disabled}
              aria-describedby={reasonId}
              onClick={onChooseFile}
              className="max-w-full"
            >
              {fileIcon}
              <span className="min-w-0 truncate">{fileName ? labels.replaceFile : labels.chooseFile}</span>
            </Button>
          )}
          {active && onStop && (
            <Button
              size="sm"
              disabled={disabled}
              loading={pending}
              aria-describedby={reasonId}
              onClick={onStop}
              className="max-w-full"
            >
              <span className="min-w-0 truncate">{labels.stop}</span>
            </Button>
          )}
          {mode !== "none" && !active && onStart && (
            <Button
              size="sm"
              variant="primary"
              disabled={disabled || needsFile}
              loading={pending}
              aria-describedby={startDescribedBy || undefined}
              onClick={onStart}
              className="max-w-full"
            >
              <span className="min-w-0 truncate">{labels.start}</span>
            </Button>
          )}
          {needsFile && !active && onStart && (
            <span id={`${baseId}-needs`} className="min-w-0 text-xs text-muted-foreground">
              {labels.needsFile}
            </span>
          )}
          {disabledReason && (
            <span
              id={`${baseId}-reason`}
              className="min-w-0 basis-full text-xs text-muted-foreground [overflow-wrap:anywhere]"
              dir="auto"
            >
              {disabledReason}
            </span>
          )}
        </div>
      )}
    </section>
  )
}

export { CameraInputCard }
