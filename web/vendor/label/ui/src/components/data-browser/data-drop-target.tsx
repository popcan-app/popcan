import { CircleAlert, Upload, X } from "lucide-react"
import { useState, type ComponentProps, type DragEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { checkFiles, type Rejection } from "../data-display/files"

export const databaseAccept = ".db,.sqlite,.sqlite3,.db3"

export interface DataDropTargetProps extends Omit<ComponentProps<"div">, "title" | "onDrop"> {
  onFiles: (accepted: File[], rejected: Rejection<File>[]) => void
  accept?: string
  maxSize?: number
  maxFiles?: number
  disabled?: boolean
  title?: ReactNode
  description?: ReactNode
  over?: boolean
  error?: ReactNode
  onDismissError?: () => void
  dismissLabel?: string
  children: ReactNode
}

export interface DataDropTargetLabels {
  title: string
  dismissLabel: string
}

export const dataDropTargetLabels: DataDropTargetLabels = {
  title: "Drop a database to add it",
  dismissLabel: "Dismiss",
}

function hasFiles(event: DragEvent<HTMLElement>) {
  return [...event.dataTransfer.types].includes("Files")
}

function DataDropTarget({
  onFiles,
  accept = databaseAccept,
  maxSize,
  maxFiles = 1,
  disabled = false,
  title = dataDropTargetLabels.title,
  description,
  over: overProp,
  error,
  onDismissError,
  dismissLabel = dataDropTargetLabels.dismissLabel,
  className,
  children,
  ...props
}: DataDropTargetProps) {
  const [dragging, setOver] = useState(false)
  const over = overProp ?? dragging
  const hasError = error !== undefined && error !== null && error !== false && error !== ""

  const enter = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFiles(event)) return
    event.preventDefault()
    event.dataTransfer.dropEffect = disabled ? "none" : "copy"
    if (!disabled && !dragging) setOver(true)
  }

  return (
    <div
      data-slot="data-drop-target"
      data-state={over ? "over" : "idle"}
      data-disabled={disabled || undefined}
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
        if (disabled) return
        const { accepted, rejected } = checkFiles([...event.dataTransfer.files], { accept, maxSize, maxFiles })
        onFiles(accepted, rejected)
      }}
      className={cn("relative flex min-h-0 min-w-0 flex-col", className)}
      {...props}
    >
      {children}
      <div
        data-slot="data-drop-target-live"
        aria-live="assertive"
        className="pointer-events-none absolute inset-x-3 top-3 z-20 grid min-w-0 empty:hidden"
      >
        {hasError && (
          <div
            data-slot="data-drop-target-error"
            className="pointer-events-auto flex min-w-0 items-start gap-2 rounded-lg bg-danger-soft py-2 ps-3 pe-1.5 text-sm text-danger shadow-float [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            <p className="min-w-0 flex-1 py-px" dir="auto">
              {error}
            </p>
            {onDismissError && (
              <IconButton label={dismissLabel} size="sm" variant="ghost" onClick={onDismissError} className="shrink-0">
                <X aria-hidden />
              </IconButton>
            )}
          </div>
        )}
      </div>
      {over && (
        <div
          data-slot="data-drop-target-overlay"
          aria-hidden
          className="pointer-events-none absolute inset-1.5 z-30 grid place-content-center justify-items-center gap-1.5 rounded-xl border border-dashed border-primary bg-primary-soft/90 p-4 text-center backdrop-blur-sm [overflow-wrap:anywhere]"
        >
          <span className="grid size-10 place-items-center rounded-xl bg-primary text-primary-foreground [&_svg]:size-5">
            <Upload />
          </span>
          <p className="min-w-0 text-sm font-medium">{title}</p>
          {description && <p className="min-w-0 text-xs text-muted-foreground">{description}</p>}
        </div>
      )}
    </div>
  )
}

export { DataDropTarget }
