import { Camera, CircleAlert, CircleCheck, QrCode, ScanText } from "lucide-react"
import { useId, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import type { RejectReason } from "../data-display/files"

export const captureModes = ["document", "qr", "photo"] as const

export type CaptureMode = (typeof captureModes)[number]
export type CaptureStatus = "idle" | "sending" | "done" | "error"

export interface CaptureLabels {
  titles: Record<CaptureMode, string>
  descriptions: Record<CaptureMode, string>
  buttons: Record<CaptureMode, string>
  again: Record<CaptureMode, string>
  sending: string
  done: string
  failed: string
  notPicture: string
  tooLarge: string
}

export const captureLabels: CaptureLabels = {
  titles: { document: "Scan a document", qr: "Scan a code", photo: "Take a photo" },
  descriptions: {
    document: "Hold the page flat and fill the frame.",
    qr: "Point the camera at the code.",
    photo: "Use the camera or pick a picture.",
  },
  buttons: { document: "Scan", qr: "Scan code", photo: "Take photo" },
  again: { document: "Scan again", qr: "Scan again", photo: "Take another" },
  sending: "Sending the picture…",
  done: "Saved",
  failed: "Could not send the picture",
  notPicture: "That file is not a picture",
  tooLarge: "The picture is too large",
}

export const defaultCaptureMaxSize = 20 * 1024 * 1024

const pictureNames = /\.(?:jpe?g|png|gif|webp|heic|heif|avif|bmp|tiff?)$/i

export function captureRefusal(file: File, maxSize = defaultCaptureMaxSize): RejectReason | undefined {
  const type = file.type.toLowerCase().split(";")[0]?.trim() ?? ""
  const picture = type === "" ? pictureNames.test(file.name) : type.startsWith("image/") && type !== "image/svg+xml"
  if (!picture) return "type"
  return file.size > maxSize ? "size" : undefined
}

export interface CaptureProps extends Omit<ComponentProps<"section">, "title"> {
  mode: CaptureMode
  onPicture: (file: File) => void
  status?: CaptureStatus
  result?: ReactNode
  error?: ReactNode
  disabled?: boolean
  maxSize?: number
  title?: ReactNode
  description?: ReactNode
  headingAs?: "h2" | "h3" | "h4"
  labels?: Partial<CaptureLabels>
}

const icons = { document: ScanText, qr: QrCode, photo: Camera } as const

function Capture({
  mode,
  onPicture,
  status = "idle",
  result,
  error,
  disabled = false,
  maxSize = defaultCaptureMaxSize,
  title,
  description,
  headingAs: Heading = "h3",
  labels: overrides,
  className,
  ...props
}: CaptureProps) {
  const labels = { ...captureLabels, ...overrides }
  const input = useRef<HTMLInputElement>(null)
  const [refused, setRefused] = useState<RejectReason | undefined>()
  const titleId = useId()
  const descriptionId = useId()
  const Icon = icons[mode] ?? Camera
  const sending = status === "sending"
  const off = disabled || sending

  const take = (list: FileList | null) => {
    const file = list?.[0]
    if (!file || off) return
    const reason = captureRefusal(file, maxSize)
    setRefused(reason)
    if (reason === undefined) onPicture(file)
  }

  const note: ReactNode =
    refused === "type"
      ? labels.notPicture
      : refused === "size"
        ? labels.tooLarge
        : status === "sending"
          ? labels.sending
          : status === "error"
            ? (error ?? labels.failed)
            : status === "done"
              ? labels.done
              : null
  const bad = refused !== undefined || status === "error"

  return (
    <section
      data-slot="capture"
      data-mode={mode}
      data-status={status}
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
      aria-busy={sending || undefined}
      className={cn("grid min-w-0 justify-items-center gap-2 rounded-xl bg-muted px-4 py-6 text-center", className)}
      {...props}
    >
      <span
        aria-hidden
        className="grid size-14 place-items-center rounded-2xl bg-background text-foreground [&_svg]:size-7"
      >
        <Icon />
      </span>
      <Heading id={titleId} className="min-w-0 text-base font-semibold [overflow-wrap:anywhere]">
        {title ?? labels.titles[mode]}
      </Heading>
      <p id={descriptionId} className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
        {description ?? labels.descriptions[mode]}
      </p>
      <Button className="mt-1 max-w-full" disabled={off} onClick={() => input.current?.click()}>
        <span className="truncate">{status === "done" ? labels.again[mode] : labels.buttons[mode]}</span>
      </Button>
      <input
        ref={input}
        type="file"
        tabIndex={-1}
        aria-hidden
        className="sr-only"
        accept="image/*"
        capture="environment"
        disabled={off}
        onChange={(event) => {
          take(event.currentTarget.files)
          event.currentTarget.value = ""
        }}
      />
      <p
        data-slot="capture-status"
        role="status"
        className={cn(
          "flex min-w-0 items-center gap-1.5 text-sm empty:-mt-2 [&_svg]:size-4 [&_svg]:shrink-0",
          bad ? "text-danger" : "text-muted-foreground",
        )}
      >
        {note !== null && bad && <CircleAlert aria-hidden />}
        {note !== null && !bad && status === "done" && <CircleCheck aria-hidden className="text-ok" />}
        {note !== null && <span className="min-w-0 [overflow-wrap:anywhere]">{note}</span>}
      </p>
      {result !== undefined && status === "done" && (
        <div data-slot="capture-result" className="min-w-0 text-sm [overflow-wrap:anywhere]" dir="auto">
          {result}
        </div>
      )}
    </section>
  )
}

export { Capture }
