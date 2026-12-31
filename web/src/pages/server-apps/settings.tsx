import { Field, Input } from "@popcan/ui"
import { useState } from "react"
import type { ServerAppFiles, ServerAppPart, ServerAppWeb } from "../../api/api.gen"
import { t } from "../../i18n"
import { Act, ChooseField, Flip } from "../settings/quiet"
import { formOf, memoryFits, MIN_MB, nameFits, portFits, wantedOf, withSettings } from "./model"

const small = "max-w-60 max-md:max-w-none"

/** Memory and page of an app. Its answer is the owner's own changes of the file. */
export function SettingsForm({
  app,
  parts,
  web,
  files,
  alone = false,
  onFiles,
}: {
  app: string
  parts: readonly ServerAppPart[]
  web: ServerAppWeb | undefined
  files: ServerAppFiles
  /** It has no sign-in but the one of Popcan */
  alone?: boolean
  onFiles: (files: ServerAppFiles) => void
}) {
  const [before] = useState(() => formOf(app, parts, web))
  const [form, setForm] = useState(before)
  const [tried, setTried] = useState(false)
  const want = wantedOf(form, before)
  const change = want !== undefined && (want.page !== undefined || Object.keys(want.memory).length > 0)
  const submit = () => {
    setTried(true)
    if (!want || !change) return
    const override = withSettings(files.override, want)
    if (override !== undefined) onFiles({ ...files, override })
  }
  const wrong = (bad: boolean, text: string) => (tried && bad ? text : undefined)
  return (
    <form
      className="grid min-w-0 gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <section className="grid min-w-0 gap-4">
        <div className="grid gap-1">
          <h2 className="text-title font-medium">{t("serverapps.settings.memory")}</h2>
          <p className="text-sm text-muted-foreground">{t("serverapps.settings.memoryHint")}</p>
        </div>
        {parts.map((p) => (
          <Field
            key={p.name}
            label={t("serverapps.settings.memoryOf", { name: p.name })}
            error={wrong(
              form.memory[p.name] !== before.memory[p.name] && !memoryFits(form.memory[p.name] ?? ""),
              t("serverapps.settings.memoryBad", { least: MIN_MB }),
            )}
            className={small}
          >
            <Input
              inputMode="numeric"
              value={form.memory[p.name] ?? ""}
              onChange={(e) => setForm({ ...form, memory: { ...form.memory, [p.name]: e.target.value } })}
            />
          </Field>
        ))}
      </section>
      <section className="grid min-w-0 gap-4">
        <h2 className="text-title font-medium">{t("serverapps.settings.page")}</h2>
        {!before.page && (
          <Flip
            label={t("serverapps.settings.hasPage")}
            checked={form.page}
            onChange={(page) => setForm({ ...form, page })}
          />
        )}
        {form.page && (
          <>
            {parts.length > 1 && (
              <Field label={t("serverapps.settings.part")} className={small}>
                <ChooseField
                  label={t("serverapps.settings.part")}
                  value={form.service}
                  options={parts.map((p) => ({ value: p.name, label: p.name }))}
                  onValueChange={(service) => setForm({ ...form, service })}
                />
              </Field>
            )}
            <Field
              label={t("serverapps.settings.pagePort")}
              description={t("serverapps.settings.pagePortHint")}
              error={wrong(!portFits(form.port), t("serverapps.settings.portBad"))}
              className={small}
            >
              <Input
                inputMode="numeric"
                value={form.port}
                onChange={(e) => setForm({ ...form, port: e.target.value })}
              />
            </Field>
            <Field
              label={t("serverapps.settings.name")}
              description={t("serverapps.settings.nameHint")}
              error={wrong(!nameFits(form.name), t("serverapps.name.bad"))}
              className={small}
            >
              <Input
                dir="ltr"
                autoCapitalize="off"
                spellCheck={false}
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
              />
            </Field>
            {!alone && (
              <Flip
                label={t("serverapps.settings.popcan")}
                hint={t("serverapps.settings.popcanHint")}
                checked={form.popcan}
                onChange={(popcan) => setForm({ ...form, popcan })}
              />
            )}
            {!alone && (!form.popcan || (web?.open.length ?? 0) > 0) && (
              <Flip
                label={t("serverapps.settings.outside")}
                hint={t("serverapps.settings.outsideHint")}
                checked={form.outside}
                onChange={(outside) => setForm({ ...form, outside })}
              />
            )}
          </>
        )}
      </section>
      <div className="flex flex-wrap items-center gap-3">
        <Act type="submit" variant="neutral" disabled={want !== undefined && !change}>
          {t("serverapps.settings.look")}
        </Act>
      </div>
    </form>
  )
}
