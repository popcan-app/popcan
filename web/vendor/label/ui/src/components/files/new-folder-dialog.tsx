import { useId, useState, type FormEvent, type ReactNode } from "react"
import { Button } from "../button"
import { Dialog, DialogClose, DialogContent, DialogTrigger, type DialogContentProps } from "../dialog"
import { Field } from "../field"
import { Input } from "../input"
import { checkFolderName, maxFolderNameLength, type FolderNameProblem } from "./folder-name"

export interface NewFolderDialogLabels {
  title: string
  name: string
  placeholder: string
  create: string
  cancel: string
  empty: string
  invalid: string
  tooLong: string
  exists: string
}

export const defaultNewFolderDialogLabels: NewFolderDialogLabels = {
  title: "New folder",
  name: "Name",
  placeholder: "Untitled folder",
  create: "Create",
  cancel: "Cancel",
  empty: "Enter a name.",
  invalid: "Names can't contain / \\ : * ? \" < > | or end with a dot.",
  tooLong: `Names can be up to ${maxFolderNameLength} characters.`,
  exists: "A folder or file with this name already exists here.",
}

export interface NewFolderDialogProps extends Omit<
  DialogContentProps,
  "title" | "children" | "footer" | "description" | "onSubmit"
> {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  trigger?: ReactNode
  location?: ReactNode
  existingNames?: readonly string[]
  defaultName?: string
  onCreate: (name: string) => void
  creating?: boolean
  error?: ReactNode
  labels?: Partial<NewFolderDialogLabels>
}

const noNames: readonly string[] = []

interface FormProps {
  formId: string
  existingNames: readonly string[]
  defaultName: string
  onCreate: (name: string) => void
  creating: boolean
  error?: ReactNode
  labels: NewFolderDialogLabels
}

function NewFolderForm({ formId, existingNames, defaultName, onCreate, creating, error, labels }: FormProps) {
  const [name, setName] = useState(defaultName)
  const [tried, setTried] = useState(false)
  const problem = checkFolderName(name, existingNames)
  const shown: FolderNameProblem | null = problem === "empty" && !tried ? null : problem
  const hasServerError = error !== undefined && error !== null && error !== false && error !== ""

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setTried(true)
    if (problem || creating) return
    onCreate(name.trim())
  }

  return (
    <form id={formId} data-slot="new-folder-dialog-form" noValidate onSubmit={submit} className="grid min-w-0 gap-2">
      <Field label={labels.name} required error={shown ? labels[shown] : hasServerError ? error : undefined}>
        <Input
          autoFocus
          dir="auto"
          autoComplete="off"
          spellCheck={false}
          placeholder={labels.placeholder}
          value={name}
          readOnly={creating}
          aria-busy={creating || undefined}
          onChange={(event) => setName(event.currentTarget.value)}
        />
      </Field>
    </form>
  )
}

function NewFolderDialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  location,
  existingNames = noNames,
  defaultName = "",
  onCreate,
  creating = false,
  error,
  labels: labelOverrides,
  size = "sm",
  ...props
}: NewFolderDialogProps) {
  const labels = { ...defaultNewFolderDialogLabels, ...labelOverrides }
  const formId = useId()
  return (
    <Dialog open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
      {trigger && <DialogTrigger asChild>{trigger}</DialogTrigger>}
      <DialogContent
        data-slot="new-folder-dialog"
        size={size}
        title={labels.title}
        description={location}
        footer={
          <>
            <DialogClose asChild>
              <Button disabled={creating}>{labels.cancel}</Button>
            </DialogClose>
            <Button variant="primary" type="submit" form={formId} loading={creating}>
              {labels.create}
            </Button>
          </>
        }
        {...props}
      >
        <NewFolderForm
          formId={formId}
          existingNames={existingNames}
          defaultName={defaultName}
          onCreate={onCreate}
          creating={creating}
          error={error}
          labels={labels}
        />
      </DialogContent>
    </Dialog>
  )
}

export { NewFolderDialog }
