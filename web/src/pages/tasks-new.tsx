import {
  Button,
  Dialog,
  DialogContent,
  Field,
  Input,
  KindPicker,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Textarea,
  type TaskKind,
} from "@popcan/ui"
import { useState } from "react"
import { tasksCreate, type Task } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { errorText } from "../lib/act"
import { formText } from "../lib/form"
import { LimitFields } from "./settings/send-limits"
import { limitsDraft, limitsOf } from "./settings/send-limits-model"
import { newTask } from "./tasks-model"

export function NewTaskForm({
  refs,
  onCancel,
  onCreated,
}: {
  refs: string[]
  onCancel: () => void
  onCreated: (t: Task) => void
}) {
  const [kind, setKind] = useState<TaskKind>("script")
  const [ref, setRef] = useState("")
  const [error, setError] = useState<string>()
  const [limits, setLimits] = useState(() => limitsDraft(undefined))
  const [busy, setBusy] = useState(false)
  const chosen = ref || refs[0] || ""
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        const f = new FormData(e.currentTarget)
        const body = newTask({
          name: formText(f, "name"),
          kind,
          ref: chosen,
          prompt: formText(f, "prompt"),
          limits,
        })
        if (!body) return
        setBusy(true)
        setError(undefined)
        tasksCreate(body)
          .then(onCreated)
          .catch((err: unknown) => {
            setError(errorText(err))
            setBusy(false)
          })
      }}
    >
      <KindPicker
        {...kitProps.kindPicker}
        value={kind}
        onValueChange={setKind}
        aria-label={t("tasks.new.kind")}
        descriptions={{ script: t("tasks.new.kindScript"), agent: t("tasks.new.kindAgent") }}
        disabledKinds={refs.length === 0 ? ["script"] : undefined}
      />
      <Field label={t("tasks.new.name")}>
        <Input name="name" required maxLength={120} placeholder={t("tasks.new.namePlaceholder")} />
      </Field>
      {kind === "script" ? (
        <Field label={t("tasks.script.skill")} description={refs.length === 0 ? t("tasks.new.noSkills") : undefined}>
          <Select value={chosen} onValueChange={setRef} disabled={refs.length === 0}>
            <SelectTrigger />
            <SelectContent>
              {refs.map((r) => (
                <SelectItem key={r} value={r}>
                  <span className="font-mono">{r}</span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      ) : (
        <Field label={t("tasks.agent.instructions")}>
          <Textarea name="prompt" required rows={4} maxLength={4000} dir="auto" />
        </Field>
      )}
      <section className="grid min-w-0 content-start gap-1.5 pt-0.5">
        <h3 className="truncate text-2xs font-semibold text-muted-foreground">{t("tasks.send.title")}</h3>
        <p className="text-sm text-muted-foreground">{t("tasks.send.description")}</p>
        <LimitFields draft={limits} usage={undefined} onChange={setLimits} />
      </section>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t("common.action.cancel")}
        </Button>
        <Button type="submit" variant="primary" disabled={busy || !limitsOf(limits) || (kind === "script" && !chosen)}>
          {t("tasks.new.create")}
        </Button>
      </div>
    </form>
  )
}

export function NewTaskDialog({
  open,
  onOpenChange,
  refs,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  refs: string[]
  onCreated: (t: Task) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("tasks.new.title")}>
        <NewTaskForm
          refs={refs}
          onCancel={() => onOpenChange(false)}
          onCreated={(task) => {
            onOpenChange(false)
            onCreated(task)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}
