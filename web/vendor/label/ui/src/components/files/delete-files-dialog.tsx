import type { ReactNode } from "react"
import { AlertDialog, AlertDialogContent, AlertDialogTrigger, type AlertDialogContentProps } from "../alert-dialog"

export interface DeleteFilesDialogLabels {
  title: (count: number) => string
  description: (count: number) => string
  confirm: string
  cancel: string
  more: (count: number) => string
}

export const deleteFilesDialogLabels: DeleteFilesDialogLabels = {
  title: (count) => (count === 1 ? "Delete 1 item?" : `Delete ${count} items?`),
  description: (count) => (count === 1 ? "It can't be restored." : "They can't be restored."),
  confirm: "Delete",
  cancel: "Cancel",
  more: (count) => `and ${count} more`,
}

export interface DeleteFilesDialogProps extends Omit<
  AlertDialogContentProps,
  "title" | "description" | "confirmLabel" | "cancelLabel" | "onConfirm" | "tone" | "confirming" | "children"
> {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  trigger?: ReactNode
  items: readonly { id: string; name: string }[]
  onConfirm: () => void
  deleting?: boolean
  maxItems?: number
  labels?: Partial<DeleteFilesDialogLabels>
}

function DeleteFilesDialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  items,
  onConfirm,
  deleting = false,
  maxItems = 5,
  labels,
  ...props
}: DeleteFilesDialogProps) {
  const text = { ...deleteFilesDialogLabels, ...labels }
  const cap = Number.isFinite(maxItems) ? Math.max(1, Math.floor(maxItems)) : 5
  const shown = items.slice(0, cap)
  const rest = items.length - shown.length
  return (
    <AlertDialog open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
      {trigger && <AlertDialogTrigger asChild>{trigger}</AlertDialogTrigger>}
      <AlertDialogContent
        data-slot="delete-files-dialog"
        title={text.title(items.length)}
        description={text.description(items.length)}
        confirmLabel={text.confirm}
        cancelLabel={text.cancel}
        tone="danger"
        confirming={deleting}
        onConfirm={(event) => {
          if (open !== undefined) event.preventDefault()
          if (!deleting) onConfirm()
        }}
        {...props}
      >
        {shown.length > 0 && (
          <ul data-slot="delete-files-dialog-names" className="grid min-w-0 gap-0.5 text-sm">
            {shown.map((item) => (
              <li key={item.id} className="min-w-0 truncate" dir="auto" title={item.name}>
                {item.name}
              </li>
            ))}
            {rest > 0 && <li className="text-muted-foreground tabular-nums">{text.more(rest)}</li>}
          </ul>
        )}
      </AlertDialogContent>
    </AlertDialog>
  )
}

export { DeleteFilesDialog }
