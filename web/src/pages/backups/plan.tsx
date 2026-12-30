import { Checkbox, Field, Input, RadioGroup, RadioGroupItem, SettingsSelect, Switch } from "@popcan/ui"
import { useState } from "react"
import { backupsPlanPut, type BackupPlace, type BackupPlan, type BackupRules } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { dailyAt, dailySpec, type Settings } from "../../lib/settings"
import { keepsNothing, partsFor } from "../backups-model"
import { ask } from "./ask"
import { Act, Dlg, Note, pick, Row, Rows } from "./bits"
import { SoundRow } from "./sound"
import { placeName, PRESET } from "./words"

const PRESETS = ["light", "full", "off", "own"] as const
const KEEP = { last: 365, daily: 365, weekly: 260, monthly: 120 } as const
const NAMES = {
  last: "backups.preset.last",
  daily: "backups.preset.days",
  weekly: "backups.preset.weeks",
  monthly: "backups.preset.months",
} as const
const NEVER = "never"

type Every = BackupRules["checkEvery"]

export function planOf(plan: BackupPlan): string {
  const preset = t(PRESET[plan.preset].name)
  if (plan.preset === "off") return preset
  const time = dailyAt(plan.schedule)
  return time ? t("backups.plan.on", { preset, time }) : t("backups.plan.own", { preset })
}

function EveryRow({
  label,
  hint,
  value,
  onChange,
}: {
  label: string
  hint: string
  value: Every
  onChange: (every: Every) => void
}) {
  return (
    <Row label={label} hint={hint}>
      <SettingsSelect
        label={label}
        className={pick}
        options={[
          { value: "week", label: t("backups.preset.week") },
          { value: "month", label: t("backups.preset.month") },
          { value: NEVER, label: t("backups.preset.never") },
        ]}
        value={value ?? NEVER}
        onValueChange={(v) => onChange(v === "week" || v === "month" ? v : undefined)}
      />
    </Row>
  )
}

function Detail({ rules, onChange }: { rules: BackupRules; onChange: (rules: BackupRules) => void }) {
  const { checkEvery, checkParts, trialEvery, keep } = rules
  const set = (next: Partial<BackupRules>) => onChange({ keep, checkEvery, checkParts, trialEvery, ...next })
  return (
    <div className="grid gap-4">
      <div className="grid gap-2.5">
        <div className="grid gap-0.5">
          <h3 className="text-sm font-medium">{t("backups.preset.keep")}</h3>
          <Note>{t("backups.preset.keepHint")}</Note>
        </div>
        <div className="grid grid-cols-4 gap-3 max-md:grid-cols-2">
          {(["last", "daily", "weekly", "monthly"] as const).map((id) => (
            <Field key={id} label={t(NAMES[id])}>
              <Input
                name={id}
                inputMode="numeric"
                className="tabular-nums max-md:min-h-11"
                value={String(keep[id])}
                onChange={(e) => {
                  const n = Number(e.target.value.replace(/\D/g, ""))
                  set({ keep: { ...keep, [id]: Math.min(n, KEEP[id]) } })
                }}
              />
            </Field>
          ))}
        </div>
        {keepsNothing(rules) ? <ErrorLine text={t("backups.preset.nothing")} /> : null}
      </div>
      <Rows>
        <EveryRow
          label={t("backups.preset.check")}
          hint={t("backups.preset.checkHint")}
          value={checkEvery}
          onChange={(every) => set({ checkEvery: every, checkParts: partsFor(every) })}
        />
        <EveryRow
          label={t("backups.preset.trial")}
          hint={t("backups.check.tryHint")}
          value={trialEvery}
          onChange={(every) => set({ trialEvery: every })}
        />
      </Rows>
    </div>
  )
}

export function PlacesField({
  places,
  to,
  fixed,
  hint,
  onChange,
}: {
  places: readonly BackupPlace[]
  to: readonly string[]
  /** The place that cannot be left out. */
  fixed?: string
  hint?: string
  onChange: (to: string[]) => void
}) {
  if (places.length < 2) return null
  return (
    <fieldset className="grid gap-2.5">
      <legend className="mb-2.5 text-sm font-medium">{t("backups.preset.places")}</legend>
      {hint ? <Note>{hint}</Note> : null}
      {places.map((p) => (
        <Field key={p.id} layout="choice" label={<bdi>{placeName(p)}</bdi>}>
          <Checkbox
            checked={to.includes(p.id)}
            disabled={p.id === fixed}
            onCheckedChange={(on) => onChange(on === true ? [...to, p.id] : to.filter((id) => id !== p.id))}
          />
        </Field>
      ))}
      {to.length === 0 ? <ErrorLine text={t("backups.preset.placesNone")} /> : null}
    </fieldset>
  )
}

export function PlanDialog({
  plan,
  places,
  phone,
  sound,
  s,
  onSaved,
  onClose,
}: {
  plan: BackupPlan
  places: readonly BackupPlace[]
  /** Whether this server can copy the phone. */
  phone: boolean
  /** What the recordings of calls take. */
  sound?: number
  s: Settings
  onSaved: () => void
  onClose: () => void
}) {
  const [preset, setPreset] = useState(plan.preset)
  const [rules, setRules] = useState(keepsNothing(plan.rules) ? plan.light : plan.rules)
  const [time, setTime] = useState(dailyAt(plan.schedule))
  const [to, setTo] = useState<readonly string[]>(plan.places)
  const [mine, setMine] = useState<Readonly<Record<string, string>>>({})
  const [recorded, setRecorded] = useState(plan.sound)
  const [busy, setBusy] = useState(false)
  const valueOf = (key: string) => mine[key] ?? s.get(key)
  const own = preset === "own"
  const bad = to.length === 0 || (own && keepsNothing(rules)) || (preset !== "off" && time === "")
  const save = () => {
    setBusy(true)
    void ask(async () => {
      await backupsPlanPut({
        preset,
        places: [...to],
        schedule: (time && dailySpec(time)) || plan.schedule,
        ...(own ? { rules } : {}),
        ...(recorded === plan.sound ? {} : { sound: recorded }),
      })
      for (const [key, value] of Object.entries(mine)) if (value !== s.get(key)) await s.put(key, value)
      onSaved()
      onClose()
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.preset.title")}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.cancel")}</Act>
          <Act variant="neutral" disabled={bad} loading={busy} onClick={save}>
            {t("common.action.save")}
          </Act>
        </>
      }
    >
      <RadioGroup
        aria-label={t("backups.preset.title")}
        className="gap-3.5"
        value={preset}
        onValueChange={(v) => {
          const next = PRESETS.find((p) => p === v) ?? preset
          if (next === "own" && preset !== "own" && preset !== "off") setRules(plan[preset])
          setPreset(next)
        }}
      >
        {PRESETS.map((id) => (
          <RadioGroupItem key={id} value={id} label={t(PRESET[id].name)} description={t(PRESET[id].text)} />
        ))}
      </RadioGroup>
      {own ? <Detail rules={rules} onChange={setRules} /> : null}
      <Rows>
        {preset === "off" ? null : (
          <Row label={t("backups.plan.at")} hint={t("backups.plan.atHint")}>
            {time === undefined ? (
              <code className="font-mono text-xs">{plan.schedule}</code>
            ) : (
              <Input
                type="time"
                aria-label={t("backups.plan.atLabel")}
                className="w-28 tabular-nums max-md:min-h-11"
                value={time}
                onChange={(e) => setTime(e.target.value)}
              />
            )}
          </Row>
        )}
        {preset === "off" ? null : <SoundRow on={recorded} size={sound} onChange={setRecorded} />}
        {phone && s.ready ? (
          <Row label={t("backups.plan.before")} hint={t("backups.plan.beforeHint")}>
            <Switch
              className="max-md:before:-inset-3.5"
              aria-label={t("backups.plan.before")}
              checked={valueOf("backups.beforeUpdates") === "true"}
              onCheckedChange={(next) => setMine({ ...mine, "backups.beforeUpdates": next ? "true" : "false" })}
            />
          </Row>
        ) : null}
      </Rows>
      <PlacesField places={places} to={to} onChange={setTo} />
    </Dlg>
  )
}
