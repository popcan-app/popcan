import type { SkillSetting } from "../../api/api.gen"
import { t } from "../../i18n"
import { SettingField } from "../../lib/view-settings-dialog"
import { changedSettings, draftOf, settingOf, type Draft } from "../../lib/view-settings"

export type Drafts = Readonly<Record<string, Draft>>

const empty = (value: unknown) =>
  value === undefined || value === null || value === "" || (Array.isArray(value) && value.length === 0)

/** What goes with the yes, and whether something needed has no value yet. */
export function answersOf(fields: readonly SkillSetting[], drafts: Drafts) {
  const { values, bad } = changedSettings(fields, drafts)
  const valueOf = (f: SkillSetting) =>
    Object.hasOwn(drafts, f.name) ? settingOf(f, drafts[f.name] ?? draftOf(f)) : f.value
  const missing = fields.some((f) => f.needed && f.kind !== "other" && empty(valueOf(f)))
  return { values, bad, missing }
}

/** The settings of a pack before it starts. What has a good value already stays folded. */
export function SettingsForm({
  fields,
  drafts,
  onDrafts,
}: {
  fields: readonly SkillSetting[]
  drafts: Drafts
  onDrafts: (drafts: Drafts) => void
}) {
  if (fields.length === 0) return null
  const { bad } = answersOf(fields, drafts)
  const drawn = (list: readonly SkillSetting[]) =>
    list.map((f) => (
      <SettingField
        key={f.name}
        field={f}
        draft={drafts[f.name] ?? draftOf(f)}
        bad={bad.includes(f.name)}
        onChange={(draft) => onDrafts({ ...drafts, [f.name]: draft })}
      />
    ))
  const needed = fields.filter((f) => f.needed)
  const more = fields.filter((f) => !f.needed)
  return (
    <section aria-label={t("packs.settings.title")} className="grid min-w-0 gap-4">
      <h2 className="text-title font-medium">{t("packs.settings.title")}</h2>
      {drawn(needed)}
      {more.length > 0 &&
        (needed.length === 0 && more.length < 4 ? (
          drawn(more)
        ) : (
          <details className="min-w-0">
            <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
              {t("packs.settings.optional")}
            </summary>
            <div className="grid min-w-0 gap-4 pt-3">{drawn(more)}</div>
          </details>
        ))}
    </section>
  )
}
