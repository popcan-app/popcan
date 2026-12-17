import { Button, Dialog, DialogContent, Empty, Field, Input, LoadError, Switch, Textarea } from "@popcan/ui"
import { useState } from "react"
import { viewsConfig, viewsConfigSet, type ViewConfigField } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "./use-query"
import { changedSettings, draftOf, type Draft } from "./view-settings"

function Setting({
  field,
  draft,
  bad,
  onChange,
}: {
  field: ViewConfigField
  draft: Draft
  bad: boolean
  onChange: (draft: Draft) => void
}) {
  const description = t("views.settings.usedBy", { views: field.views.join(", ") })
  const label = <bdi className="font-mono">{field.name}</bdi>
  const error = bad ? t("views.settings.badNumber") : undefined
  switch (field.kind) {
    case "switch":
      return (
        <Field label={label} description={description} layout="row">
          <Switch checked={draft === true} onCheckedChange={onChange} />
        </Field>
      )
    case "list":
      return (
        <Field label={label} description={`${description} ${t("views.settings.listHint")}`}>
          <Textarea rows={4} value={String(draft)} onChange={(e) => onChange(e.target.value)} />
        </Field>
      )
    case "other":
      return (
        <Field label={label} description={`${description} ${t("views.settings.other")}`}>
          <Input readOnly className="font-mono" value={JSON.stringify(field.value)} />
        </Field>
      )
    default:
      return (
        <Field label={label} description={description} error={error}>
          <Input
            inputMode={field.kind === "number" ? "decimal" : undefined}
            maxLength={500}
            dir="auto"
            value={String(draft)}
            onChange={(e) => onChange(e.target.value)}
          />
        </Field>
      )
  }
}

function Settings({ skill, onClose, onSaved }: { skill: string; onClose: () => void; onSaved: () => void }) {
  const q = useQuery(`views-config:${skill}`, () => viewsConfig({ skill }))
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string>()
  if (q.error) return <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />
  if (!q.data) return <p className="text-sm text-muted-foreground">{t("views.settings.loading")}</p>
  const fields = q.data.fields
  if (fields.length === 0) return <Empty title={t("views.settings.none")} />
  const { values, bad } = changedSettings(fields, drafts)
  const save = async (next: Record<string, unknown>) => {
    setSaving(true)
    setError(undefined)
    try {
      await viewsConfigSet({ skill }, { values: next })
      onSaved()
      onClose()
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("app.error"))
    }
    setSaving(false)
  }
  const changed = fields.filter((f) => f.changed)
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (bad.length === 0) void save(values)
      }}
    >
      {fields.map((f) => (
        <Setting
          key={f.name}
          field={f}
          draft={drafts[f.name] ?? draftOf(f)}
          bad={bad.includes(f.name)}
          onChange={(draft) => setDrafts((old) => ({ ...old, [f.name]: draft }))}
        />
      ))}
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        {changed.length > 0 && (
          <Button
            variant="ghost"
            disabled={saving}
            onClick={() => void save(Object.fromEntries(changed.map((f) => [f.name, null])))}
          >
            {t("views.settings.reset")}
          </Button>
        )}
        <Button
          type="submit"
          variant="primary"
          loading={saving}
          disabled={bad.length > 0 || Object.keys(values).length === 0}
        >
          {t("views.settings.save")}
        </Button>
      </div>
    </form>
  )
}

/** Edits what the widgets, pages and Wallet items of a skill can be set to. */
export function ViewSettingsDialog({
  skill,
  name,
  onClose,
  onSaved,
}: {
  skill: string | undefined
  name: string
  onClose: () => void
  onSaved: () => void
}) {
  return (
    <Dialog open={skill !== undefined} onOpenChange={(open) => !open && onClose()}>
      {skill !== undefined && (
        <DialogContent
          {...kitProps.dialogContent}
          title={t("views.settings.title", { name })}
          description={t("views.settings.description")}
          showClose
        >
          <Settings skill={skill} onClose={onClose} onSaved={onSaved} />
        </DialogContent>
      )}
    </Dialog>
  )
}
