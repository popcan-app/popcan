import { useId, useState, type FocusEvent, type FormEvent, type ReactNode } from "react"
import { Button } from "../button"
import { Dialog, DialogClose, DialogContent, DialogTrigger, type DialogContentProps } from "../dialog"
import { Field } from "../field"
import { Input } from "../input"
import { checkFolderName, folderNameKey, maxFolderNameLength, type FolderNameProblem } from "./folder-name"

export interface RenameDialogLabels {
  title: string
  name: string
  rename: string
  cancel: string
  empty: string
  invalid: string
  tooLong: string
  exists: string
}

export const renameDialogLabels: RenameDialogLabels = {
  title: "Rename",
  name: "Name",
  rename: "Rename",
  cancel: "Cancel",
  empty: "Enter a name.",
  invalid: "Names can't contain / \\ : * ? \" < > | or end with a dot.",
  tooLong: `Names can be up to ${maxFolderNameLength} characters.`,
  exists: "A folder or file with this name already exists here.",
}

export interface RenameDialogProps extends Omit<
  DialogContentProps,
  "title" | "children" | "footer" | "description" | "onSubmit"
> {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  trigger?: ReactNode
  location?: ReactNode
  name: string
  folder?: boolean
  existingNames?: readonly string[]
  onRename: (name: string) => void
  renaming?: boolean
  error?: ReactNode
  labels?: Partial<RenameDialogLabels>
}

const noNames: readonly string[] = []

export function renameProblem(
  draft: string,
  current: string,
  existing: readonly string[] = [],
): FolderNameProblem | "unchanged" | null {
  const own = folderNameKey(current)
  const problem = checkFolderName(
    draft,
    existing.filter((other) => folderNameKey(other) !== own),
  )
  if (problem) return problem
  return draft.trim() === current.trim() ? "unchanged" : null
}

export function baseNameEnd(name: string, folder: boolean): number {
  if (folder) return name.length
  const dot = name.lastIndexOf(".")
  return dot > 0 ? dot : name.length
}

function RenameDialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  location,
  name,
  folder = false,
  existingNames = noNames,
  onRename,
  renaming = false,
  error,
  labels: labelOverrides,
  size = "sm",
  ...props
}: RenameDialogProps) {
  const labels = { ...renameDialogLabels, ...labelOverrides }
  const formId = useId()
  const [draft, setDraft] = useState(name)
  const [draftFor, setDraftFor] = useState(name)
  if (draftFor !== name) {
    setDraftFor(name)
    setDraft(name)
  }
  const problem = renameProblem(draft, name, existingNames)
  const shown = problem === "unchanged" ? null : problem
  const hasServerError = error !== undefined && error !== null && error !== false && error !== ""

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (problem || renaming) return
    onRename(draft.trim())
  }

  const selectBase = (event: FocusEvent<HTMLInputElement>) => {
    event.currentTarget.setSelectionRange(0, baseNameEnd(event.currentTarget.value, folder))
  }

  return (
    <Dialog
      open={open}
      defaultOpen={defaultOpen}
      onOpenChange={(next) => {
        if (next) setDraft(name)
        onOpenChange?.(next)
      }}
    >
      {trigger && <DialogTrigger asChild>{trigger}</DialogTrigger>}
      <DialogContent
        data-slot="rename-dialog"
        size={size}
        title={labels.title}
        description={location}
        footer={
          <>
            <DialogClose asChild>
              <Button disabled={renaming}>{labels.cancel}</Button>
            </DialogClose>
            <Button variant="primary" type="submit" form={formId} loading={renaming} disabled={problem === "unchanged"}>
              {labels.rename}
            </Button>
          </>
        }
        {...props}
      >
        <form id={formId} data-slot="rename-dialog-form" noValidate onSubmit={submit} className="grid min-w-0 gap-2">
          <Field label={labels.name} required error={shown ? labels[shown] : hasServerError ? error : undefined}>
            <Input
              autoFocus
              dir="auto"
              autoComplete="off"
              spellCheck={false}
              value={draft}
              readOnly={renaming}
              aria-busy={renaming || undefined}
              onFocus={selectBase}
              onChange={(event) => setDraft(event.currentTarget.value)}
            />
          </Field>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export { RenameDialog }
