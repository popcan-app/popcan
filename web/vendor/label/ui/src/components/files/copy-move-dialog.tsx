import { useId, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Callout } from "../callout"
import { Dialog, DialogClose, DialogContent, DialogTrigger, type DialogContentProps } from "../dialog"
import { Progress } from "../meter"
import { RadioGroup, RadioGroupItem } from "../radio-group"
import { StorageTree, type StorageRoot, type StorageSelection } from "./storage-tree"

export type TransferMode = "copy" | "move"

export type ConflictPolicy = "keep-both" | "replace" | "skip"

export const conflictPolicies: readonly ConflictPolicy[] = ["keep-both", "replace", "skip"]

export interface CopyMoveDialogLabels {
  title: (mode: TransferMode, count: number) => string
  destination: string
  noDestination: string
  sameFolder: string
  to: (path: string) => string
  conflicts: (count: number) => string
  keepBoth: string
  keepBothDescription: string
  replace: string
  replaceDescription: string
  skip: string
  skipDescription: string
  confirm: (mode: TransferMode) => string
  retry: string
  cancel: string
  progress: (mode: TransferMode) => string
  errorTitle: string
}

function defaultTitle(mode: TransferMode, count: number) {
  const verb = mode === "copy" ? "Copy" : "Move"
  return count === 1 ? `${verb} 1 item` : `${verb} ${count} items`
}

export const defaultCopyMoveDialogLabels: CopyMoveDialogLabels = {
  title: defaultTitle,
  destination: "Destination",
  noDestination: "Choose a folder.",
  sameFolder: "The items are already in this folder.",
  to: (path) => `To ${path}`,
  conflicts: (count) =>
    count === 1
      ? "1 item has the same name as one already there."
      : `${count} items have the same name as ones already there.`,
  keepBoth: "Keep both",
  keepBothDescription: "Add a number to the new name",
  replace: "Replace",
  replaceDescription: "Overwrite what is there",
  skip: "Skip",
  skipDescription: "Leave those items out",
  confirm: (mode) => (mode === "copy" ? "Copy" : "Move"),
  retry: "Try again",
  cancel: "Cancel",
  progress: (mode) => (mode === "copy" ? "Copying" : "Moving"),
  errorTitle: "Something went wrong",
}

export interface CopyMoveDialogProps extends Omit<
  DialogContentProps,
  "title" | "children" | "footer" | "description" | "onSubmit"
> {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  trigger?: ReactNode
  mode: TransferMode
  itemCount: number
  itemName?: string
  roots: readonly StorageRoot[]
  source?: StorageSelection | null
  destination?: StorageSelection | null
  defaultDestination?: StorageSelection | null
  onDestinationChange?: (destination: StorageSelection) => void
  conflicts?: number
  conflictPolicy?: ConflictPolicy
  defaultConflictPolicy?: ConflictPolicy
  onConflictPolicyChange?: (policy: ConflictPolicy) => void
  working?: boolean
  progress?: number | null
  progressText?: string
  error?: ReactNode
  onConfirm: (destination: StorageSelection, policy: ConflictPolicy) => void
  onCancel?: () => void
  labels?: Partial<CopyMoveDialogLabels>
}

export function sameSelection(a: StorageSelection | null | undefined, b: StorageSelection | null | undefined): boolean {
  if (!a || !b) return false
  return a.rootId === b.rootId && (a.folderId ?? "") === (b.folderId ?? "")
}

export function selectionPath(roots: readonly StorageRoot[], selection: StorageSelection): string | null {
  const root = roots.find((candidate) => candidate.id === selection.rootId)
  if (!root) return null
  if (selection.folderId === undefined) return root.label
  const folder = root.folders?.find((candidate) => candidate.id === selection.folderId)
  return folder ? `${root.label} / ${folder.name}` : null
}

function isConflictPolicy(value: string): value is ConflictPolicy {
  return (conflictPolicies as readonly string[]).includes(value)
}

function CopyMoveDialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  mode,
  itemCount,
  itemName,
  roots,
  source,
  destination,
  defaultDestination = null,
  onDestinationChange,
  conflicts = 0,
  conflictPolicy,
  defaultConflictPolicy = "keep-both",
  onConflictPolicyChange,
  working = false,
  progress = null,
  progressText,
  error,
  onConfirm,
  onCancel,
  labels: labelOverrides,
  className,
  ...props
}: CopyMoveDialogProps) {
  const labels = { ...defaultCopyMoveDialogLabels, ...labelOverrides }
  const base = useId()
  const hintId = `${base}-hint`
  const [target, setTarget] = useControllable<StorageSelection | null>(destination, defaultDestination, (next) => {
    if (next) onDestinationChange?.(next)
  })
  const [policy, setPolicy] = useControllable(conflictPolicy, defaultConflictPolicy, onConflictPolicyChange)
  const count = Math.max(0, Math.floor(Number.isFinite(itemCount) ? itemCount : 0))
  const conflictCount = Math.max(0, Math.floor(Number.isFinite(conflicts) ? conflicts : 0))
  const same = sameSelection(target, source)
  const path = target ? selectionPath(roots, target) : null
  const hint = !target ? labels.noDestination : same ? labels.sameFolder : path ? labels.to(path) : null
  const blocked = !target || same || count === 0
  const hasError = error !== undefined && error !== null && error !== false && error !== ""

  return (
    <Dialog open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
      {trigger && <DialogTrigger asChild>{trigger}</DialogTrigger>}
      <DialogContent
        data-slot="copy-move-dialog"
        data-mode={mode}
        data-state={working ? "working" : hasError ? "error" : "idle"}
        title={labels.title(mode, count)}
        description={itemName}
        className={className}
        footer={
          <>
            <DialogClose asChild>
              <Button onClick={onCancel}>{labels.cancel}</Button>
            </DialogClose>
            <Button
              variant="primary"
              disabled={blocked}
              loading={working}
              aria-describedby={hint ? hintId : undefined}
              onClick={() => {
                if (target && !blocked && !working) onConfirm(target, policy)
              }}
            >
              {hasError ? labels.retry : labels.confirm(mode)}
            </Button>
          </>
        }
        {...props}
      >
        <div className="grid min-w-0 gap-3">
          <fieldset disabled={working} className="grid min-w-0 gap-1.5 disabled:opacity-60">
            <legend className="mb-1.5 text-xs text-muted-foreground">{labels.destination}</legend>
            <div className="max-h-64 min-w-0 overflow-y-auto rounded-xl bg-surface-2 p-1.5 [scrollbar-width:thin]">
              <StorageTree
                label={labels.destination}
                roots={roots}
                selected={target}
                onSelect={(next) => setTarget(next)}
              />
            </div>
            <p
              id={hintId}
              data-slot="copy-move-dialog-hint"
              aria-live="polite"
              className={cn(
                "min-h-5 min-w-0 truncate text-xs",
                same || !target ? "text-muted-foreground" : "text-foreground",
              )}
              dir="auto"
              title={hint ?? undefined}
            >
              {hint}
            </p>
          </fieldset>
          {conflictCount > 0 && (
            <fieldset disabled={working} data-slot="copy-move-dialog-conflicts" className="grid min-w-0 gap-2">
              <legend className="mb-1.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">
                {labels.conflicts(conflictCount)}
              </legend>
              <RadioGroup
                aria-label={labels.conflicts(conflictCount)}
                value={policy}
                onValueChange={(value) => {
                  if (isConflictPolicy(value)) setPolicy(value)
                }}
              >
                <RadioGroupItem value="keep-both" label={labels.keepBoth} description={labels.keepBothDescription} />
                <RadioGroupItem value="replace" label={labels.replace} description={labels.replaceDescription} />
                <RadioGroupItem value="skip" label={labels.skip} description={labels.skipDescription} />
              </RadioGroup>
            </fieldset>
          )}
          {working && (
            <div data-slot="copy-move-dialog-progress" className="grid min-w-0 gap-1">
              <Progress
                label={labels.progress(mode)}
                value={progress}
                max={1}
                valueText={progressText ?? (progress === null ? undefined : `${Math.round(progress * 100)}%`)}
              />
              {progressText && (
                <p className="min-w-0 truncate text-xs text-muted-foreground tabular-nums" aria-hidden>
                  {progressText}
                </p>
              )}
            </div>
          )}
          {hasError && !working && (
            <div role="alert" className="min-w-0">
              <Callout tone="danger" title={labels.errorTitle}>
                {error}
              </Callout>
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

export { CopyMoveDialog }
