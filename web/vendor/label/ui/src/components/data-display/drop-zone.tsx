import { CircleAlert, CircleCheck, File as FileIcon, RotateCcw, Upload, X } from "lucide-react"
import { useId, useRef, useState, type ComponentProps, type DragEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Progress } from "../meter"
import { checkFiles, formatBytes, type Rejection } from "./files"

export type DropZoneItemStatus = "queued" | "uploading" | "done" | "error"

export interface DropZoneItem {
  id: string
  name: string
  size?: number
  status: DropZoneItemStatus
  progress?: number | null
  error?: ReactNode
}

export interface DropZoneLabels {
  title: string
  activeTitle: string
  buttonLabel: string
  removeLabel: (name: string) => string
  retryLabel: (name: string) => string
  doneLabel: string
  queuedLabel: string
  failedLabel: string
  moreLabel: (count: number) => string
}

export const dropZoneLabels: DropZoneLabels = {
  title: "Drop files here",
  activeTitle: "Release to add files",
  buttonLabel: "Choose files",
  removeLabel: (name) => `Remove ${name}`,
  retryLabel: (name) => `Retry ${name}`,
  doneLabel: "Done",
  queuedLabel: "Waiting",
  failedLabel: "Failed",
  moreLabel: (count) => (count === 1 ? "1 more file" : `${count} more files`),
}

export interface DropZoneProps extends Omit<ComponentProps<"div">, "title" | "onDrop"> {
  onFiles: (accepted: File[], rejected: Rejection<File>[]) => void
  accept?: string
  maxSize?: number
  maxFiles?: number
  multiple?: boolean
  disabled?: boolean
  title?: ReactNode
  activeTitle?: ReactNode
  description?: ReactNode
  buttonLabel?: string
  items?: readonly DropZoneItem[]
  maxItems?: number
  onRemove?: (id: string) => void
  onRetry?: (id: string) => void
  status?: ReactNode
  removeLabel?: (name: string) => string
  retryLabel?: (name: string) => string
  doneLabel?: string
  queuedLabel?: string
  failedLabel?: string
  moreLabel?: (count: number) => string
}

const noItems: readonly DropZoneItem[] = []

function hasFiles(event: DragEvent<HTMLElement>) {
  return [...event.dataTransfer.types].includes("Files")
}

interface ItemRowProps {
  item: DropZoneItem
  onRemove?: (id: string) => void
  onRetry?: (id: string) => void
  removeLabel: (name: string) => string
  retryLabel: (name: string) => string
  doneLabel: string
  queuedLabel: string
  failedLabel: string
}

function ItemRow({
  item,
  onRemove,
  onRetry,
  removeLabel,
  retryLabel,
  doneLabel,
  queuedLabel,
  failedLabel,
}: ItemRowProps) {
  const size = item.size === undefined ? null : formatBytes(item.size)
  return (
    <li
      data-slot="drop-zone-item"
      data-status={item.status}
      className={cn(
        "grid min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 rounded-md px-2 py-1.5",
        item.status === "error" && "bg-danger-soft",
      )}
    >
      <span aria-hidden className="grid size-5 place-items-center text-muted-foreground [&_svg]:size-4">
        {item.status === "error" ? (
          <CircleAlert className="text-danger" />
        ) : item.status === "done" ? (
          <CircleCheck className="text-ok" />
        ) : (
          <FileIcon />
        )}
      </span>
      <span className="flex min-w-0 items-baseline gap-2 text-sm">
        <span className="min-w-0 truncate" dir="auto" title={item.name}>
          {item.name}
        </span>
        {size && <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{size}</span>}
        {item.status === "done" && <span className="shrink-0 text-xs text-ok">{doneLabel}</span>}
        {item.status === "queued" && <span className="shrink-0 text-xs text-muted-foreground">{queuedLabel}</span>}
        {item.status === "error" && <span className="shrink-0 text-xs text-danger">{failedLabel}</span>}
      </span>
      <span className="flex shrink-0 items-center gap-0.5">
        {item.status === "error" && onRetry && (
          <IconButton size="sm" label={retryLabel(item.name)} onClick={() => onRetry(item.id)}>
            <RotateCcw aria-hidden />
          </IconButton>
        )}
        {onRemove && (
          <IconButton size="sm" label={removeLabel(item.name)} onClick={() => onRemove(item.id)}>
            <X aria-hidden />
          </IconButton>
        )}
      </span>
      {item.status === "uploading" && (
        <Progress
          className="col-start-2 col-end-4"
          label={item.name}
          value={item.progress ?? null}
          max={1}
          valueText={
            item.progress === null || item.progress === undefined ? undefined : `${Math.round(item.progress * 100)}%`
          }
        />
      )}
      {item.status === "error" && item.error && (
        <p className="col-start-2 col-end-4 min-w-0 text-xs text-danger [overflow-wrap:anywhere]">{item.error}</p>
      )}
    </li>
  )
}

function DropZone({
  onFiles,
  accept,
  maxSize,
  maxFiles = 20,
  multiple = true,
  disabled = false,
  title = dropZoneLabels.title,
  activeTitle = dropZoneLabels.activeTitle,
  description,
  buttonLabel = dropZoneLabels.buttonLabel,
  items = noItems,
  maxItems = 50,
  onRemove,
  onRetry,
  status,
  removeLabel = dropZoneLabels.removeLabel,
  retryLabel = dropZoneLabels.retryLabel,
  doneLabel = dropZoneLabels.doneLabel,
  queuedLabel = dropZoneLabels.queuedLabel,
  failedLabel = dropZoneLabels.failedLabel,
  moreLabel = dropZoneLabels.moreLabel,
  className,
  ...props
}: DropZoneProps) {
  const input = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const descriptionId = useId()
  const limit = multiple ? maxFiles : 1
  const shown = items.slice(0, Math.max(0, maxItems))
  const hidden = items.length - shown.length

  const take = (list: FileList | null) => {
    if (!list || disabled) return
    const { accepted, rejected } = checkFiles([...list], { accept, maxSize, maxFiles: limit })
    onFiles(accepted, rejected)
  }

  const enter = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFiles(event)) return
    event.preventDefault()
    event.dataTransfer.dropEffect = disabled ? "none" : "copy"
    if (!disabled && !over) setOver(true)
  }

  return (
    <div
      data-slot="drop-zone"
      data-disabled={disabled || undefined}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <div
        data-slot="drop-zone-target"
        data-state={over ? "over" : "idle"}
        onDragEnter={enter}
        onDragOver={enter}
        onDragLeave={(event) => {
          if (event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget)) return
          setOver(false)
        }}
        onDrop={(event) => {
          if (!hasFiles(event)) return
          event.preventDefault()
          setOver(false)
          take(event.dataTransfer.files)
        }}
        className={cn(
          "grid min-w-0 justify-items-center gap-1.5 rounded-xl border border-dashed border-input px-4 py-6 text-center [overflow-wrap:anywhere]",
          "data-[state=over]:border-primary data-[state=over]:bg-primary-soft",
          disabled && "opacity-45",
        )}
      >
        <span
          aria-hidden
          className="grid size-10 place-items-center rounded-xl bg-muted text-muted-foreground [&_svg]:size-5"
        >
          <Upload />
        </span>
        <p className="min-w-0 text-sm font-medium">{over ? activeTitle : title}</p>
        {description && (
          <p id={descriptionId} className="min-w-0 text-xs text-muted-foreground">
            {description}
          </p>
        )}
        <Button
          size="sm"
          className="mt-1"
          disabled={disabled}
          aria-describedby={description ? descriptionId : undefined}
          onClick={() => input.current?.click()}
        >
          {buttonLabel}
        </Button>
        <input
          ref={input}
          type="file"
          tabIndex={-1}
          aria-hidden
          className="sr-only"
          accept={accept}
          multiple={multiple}
          disabled={disabled}
          onChange={(event) => {
            take(event.currentTarget.files)
            event.currentTarget.value = ""
          }}
        />
      </div>
      <div
        data-slot="drop-zone-status"
        aria-live="polite"
        className="min-w-0 text-xs text-muted-foreground empty:-mt-2"
      >
        {status}
      </div>
      {shown.length > 0 && (
        <ul data-slot="drop-zone-items" className="grid min-w-0 gap-1">
          {shown.map((item) => (
            <ItemRow
              key={item.id}
              item={item}
              onRemove={onRemove}
              onRetry={onRetry}
              removeLabel={removeLabel}
              retryLabel={retryLabel}
              doneLabel={doneLabel}
              queuedLabel={queuedLabel}
              failedLabel={failedLabel}
            />
          ))}
        </ul>
      )}
      {hidden > 0 && (
        <p data-slot="drop-zone-more" className="text-xs text-muted-foreground tabular-nums">
          {moreLabel(hidden)}
        </p>
      )}
    </div>
  )
}

export { DropZone }
