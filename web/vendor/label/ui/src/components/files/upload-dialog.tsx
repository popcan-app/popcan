import type { ReactNode } from "react"
import { Button } from "../button"
import { DropZone, type DropZoneItem } from "../data-display/drop-zone"
import { formatBytes, type Rejection } from "../data-display/files"
import { Dialog, DialogClose, DialogContent, DialogTrigger, type DialogContentProps } from "../dialog"

export interface UploadLimits {
  accept?: string
  maxSize?: number
  maxFiles?: number
}

export interface UploadDialogLabels {
  title: string
  dropTitle: string
  dropActiveTitle: string
  choose: string
  limits: (limits: UploadLimits) => string | undefined
  summary: (done: number, total: number) => string
  cancel: string
  done: string
}

function defaultLimits({ maxSize, maxFiles }: UploadLimits): string | undefined {
  const count =
    maxFiles !== undefined && Number.isFinite(maxFiles)
      ? maxFiles === 1
        ? "One file"
        : `Up to ${Math.max(0, Math.floor(maxFiles))} files`
      : undefined
  const size = maxSize !== undefined && Number.isFinite(maxSize) ? `${formatBytes(maxSize)} each` : undefined
  if (count && size) return `${count}, ${size}`
  if (count) return count
  if (size) return `Up to ${size}`
  return undefined
}

export const defaultUploadDialogLabels: UploadDialogLabels = {
  title: "Upload files",
  dropTitle: "Drop files here",
  dropActiveTitle: "Release to upload",
  choose: "Choose files",
  limits: defaultLimits,
  summary: (done, total) => `${done} of ${total} uploaded`,
  cancel: "Cancel",
  done: "Done",
}

export interface UploadDialogProps extends Omit<
  DialogContentProps,
  "title" | "children" | "footer" | "description" | "onSubmit"
> {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  trigger?: ReactNode
  destination?: ReactNode
  accept?: string
  maxSize?: number
  maxFiles?: number
  disabled?: boolean
  items?: readonly DropZoneItem[]
  maxItems?: number
  status?: ReactNode
  onUpload: (accepted: File[], rejected: Rejection<File>[]) => void
  onRemove?: (id: string) => void
  onRetry?: (id: string) => void
  onCancel: () => void
  onDone?: () => void
  labels?: Partial<UploadDialogLabels>
}

const noItems: readonly DropZoneItem[] = []

export function uploadProgress(items: readonly DropZoneItem[]): { done: number; total: number; busy: boolean } {
  let done = 0
  let busy = false
  for (const item of items) {
    if (item.status === "done") done += 1
    if (item.status === "uploading" || item.status === "queued") busy = true
  }
  return { done, total: items.length, busy }
}

function UploadDialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  destination,
  accept,
  maxSize,
  maxFiles = 20,
  disabled = false,
  items = noItems,
  maxItems,
  status,
  onUpload,
  onRemove,
  onRetry,
  onCancel,
  onDone,
  labels: labelOverrides,
  ...props
}: UploadDialogProps) {
  const labels = { ...defaultUploadDialogLabels, ...labelOverrides }
  const { done, total, busy } = uploadProgress(items)
  const summary = total > 0 ? labels.summary(done, total) : undefined
  return (
    <Dialog open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
      {trigger && <DialogTrigger asChild>{trigger}</DialogTrigger>}
      <DialogContent
        data-slot="upload-dialog"
        data-state={busy ? "uploading" : total > 0 ? "done" : "idle"}
        title={labels.title}
        description={destination}
        footer={
          <>
            {busy && <Button onClick={onCancel}>{labels.cancel}</Button>}
            {!busy && total === 0 && (
              <DialogClose asChild>
                <Button onClick={onCancel}>{labels.cancel}</Button>
              </DialogClose>
            )}
            {!busy && total > 0 && (
              <DialogClose asChild>
                <Button variant="primary" onClick={onDone}>
                  {labels.done}
                </Button>
              </DialogClose>
            )}
          </>
        }
        {...props}
      >
        <DropZone
          onFiles={onUpload}
          accept={accept}
          maxSize={maxSize}
          maxFiles={maxFiles}
          disabled={disabled}
          title={labels.dropTitle}
          activeTitle={labels.dropActiveTitle}
          buttonLabel={labels.choose}
          description={labels.limits({ accept, maxSize, maxFiles })}
          items={items}
          maxItems={maxItems}
          onRemove={onRemove}
          onRetry={onRetry}
          status={status ?? summary}
        />
      </DialogContent>
    </Dialog>
  )
}

export { UploadDialog }
