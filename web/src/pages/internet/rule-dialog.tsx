import {
  Button,
  Dialog,
  DialogContent,
  ExitPicker,
  Field,
  IconButton,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Switch,
  type RouteExit,
} from "@popcan/ui"
import { ArrowDown, ArrowUp, Plus, Trash2 } from "lucide-react"
import { useId, useState } from "react"
import type { Condition, DeviceAndroidProfile } from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { kit, kitProps } from "../../i18n/kit.gen"
import { DeleteQuestion } from "../../lib/page-parts"
import type { RuleProblems } from "./errors"
import { ErrorNote } from "./parts"
import {
  CONDITION_KINDS,
  draftProblems,
  draftReady,
  joinAppTarget,
  joinTime,
  MAX_CONDITIONS,
  MAX_NOTE,
  nextKey,
  splitAppTarget,
  splitTime,
  type ConditionKind,
  type RuleDraft,
} from "./route-model"

export interface AppOption {
  pkg: string
  label: string
}

export const whenKeys: Record<ConditionKind, MessageKey> = {
  app: "internet.routing.when.app",
  domain: "internet.routing.when.domain",
  net: "internet.routing.when.ipRange",
  time: "internet.routing.when.time",
}

const hintKeys: Partial<Record<ConditionKind, MessageKey>> = {
  app: "internetp.rule.hint.app",
  domain: "internetp.route.noSni",
  net: "internetp.rule.hint.net",
}

function ValueEditor({
  condition,
  profiles,
  appsId,
  invalid,
  onChange,
}: {
  condition: Condition
  profiles: readonly DeviceAndroidProfile[]
  appsId: string
  invalid: boolean
  onChange: (value: string) => void
}) {
  const label = t("internetp.rule.value", { kind: t(whenKeys[condition.kind]) })
  if (condition.kind === "app") {
    const { pkg, user } = splitAppTarget(condition.value)
    const extraProfiles = profiles.filter((p) => p.user > 0)
    const showProfile = extraProfiles.length > 0 || (user !== "" && user !== "0")
    const selectedProfile = user && user !== "0" ? user : "*"
    const hasSelected = selectedProfile === "*" || extraProfiles.some((p) => String(p.user) === selectedProfile)
    return (
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <Input
          aria-label={label}
          aria-invalid={invalid || undefined}
          value={pkg}
          placeholder={t("internetp.rule.placeholder.app")}
          list={appsId}
          dir="ltr"
          spellCheck={false}
          autoComplete="off"
          maxLength={255}
          className="w-56 max-w-full font-mono"
          onChange={(e) => onChange(joinAppTarget(e.currentTarget.value, selectedProfile))}
        />
        {showProfile ? (
          <Select value={selectedProfile} onValueChange={(nextUser) => onChange(joinAppTarget(pkg, nextUser))}>
            <SelectTrigger aria-label={t("internet.routing.when.profile")} className="w-36" />
            <SelectContent>
              <SelectItem value="*">{t("apps.profile.all")}</SelectItem>
              {extraProfiles.map((p) => (
                <SelectItem key={p.user} value={String(p.user)}>
                  {p.name || t("tasks.profile.item", { id: p.user })}
                </SelectItem>
              ))}
              {!hasSelected ? (
                <SelectItem value={selectedProfile}>
                  {t("tasks.profile.item", { id: Number(selectedProfile) })}
                </SelectItem>
              ) : null}
            </SelectContent>
          </Select>
        ) : null}
      </span>
    )
  }
  if (condition.kind === "time") {
    const [from, to] = splitTime(condition.value)
    return (
      <span className="flex items-center gap-1.5">
        <Input
          type="time"
          aria-label={t("internetp.rule.time.from")}
          aria-invalid={invalid || undefined}
          value={from}
          className="w-28"
          onChange={(e) => onChange(joinTime(e.currentTarget.value, to))}
        />
        <span aria-hidden>–</span>
        <Input
          type="time"
          aria-label={t("internetp.rule.time.to")}
          aria-invalid={invalid || undefined}
          value={to}
          className="w-28"
          onChange={(e) => onChange(joinTime(from, e.currentTarget.value))}
        />
      </span>
    )
  }
  const placeholder =
    condition.kind === "domain" ? t("internetp.rule.placeholder.domain") : t("internetp.rule.placeholder.net")
  return (
    <Input
      aria-label={label}
      aria-invalid={invalid || undefined}
      value={condition.value}
      placeholder={placeholder}
      dir="ltr"
      spellCheck={false}
      autoComplete="off"
      maxLength={255}
      className="w-56 max-w-full font-mono"
      onChange={(e) => onChange(e.currentTarget.value)}
    />
  )
}

function freshCondition(kind: ConditionKind): Condition {
  return {
    kind,
    value: kind === "time" ? "22:00-07:00" : kind === "net" ? "local" : "",
  }
}

export function RuleDialog({
  initial,
  isNew,
  exits,
  profiles,
  apps,
  place,
  onClose,
  onDelete,
  onSave,
}: {
  initial: RuleDraft
  isNew: boolean
  exits: readonly RouteExit[]
  profiles: readonly DeviceAndroidProfile[]
  apps: readonly AppOption[]
  /** Where the rule stands, when the list has no way to move and delete it */
  place?: { at: number; count: number }
  onClose: () => void
  onDelete: () => void
  onSave: (draft: RuleDraft, place?: number) => Promise<RuleProblems | undefined>
}) {
  const [draft, setDraft] = useState(initial)
  const [spot, setSpot] = useState(place?.at)
  const [deleting, setDeleting] = useState(false)
  const [tried, setTried] = useState(false)
  const [refused, setRefused] = useState<readonly number[]>([])
  const [error, setError] = useState<string>()
  const [saving, setSaving] = useState(false)
  const appsId = useId()
  const problems = tried ? draftProblems(draft) : []
  const bad = new Set(draft.conditions.flatMap((c, i) => (problems.includes(i) || refused.includes(c.key) ? [i] : [])))
  const submit = async () => {
    setTried(true)
    if (saving || !draftReady(draft)) return
    setSaving(true)
    setError(undefined)
    const problem = await onSave(draft, spot)
    setSaving(false)
    if (!problem) {
      onClose()
      return
    }
    setError(problem.text)
    setRefused(draft.conditions.flatMap((c, i) => (problem.conditions.includes(i) ? [c.key] : [])))
  }
  const setCondition = (i: number, c: Condition) => {
    const key = draft.conditions[i]?.key
    setRefused((r) => r.filter((k) => k !== key))
    setDraft((d) => ({ ...d, conditions: d.conditions.map((x, k) => (k === i ? { ...c, key: x.key } : x)) }))
  }
  const fresh = freshCondition
  return (
    <Dialog open onOpenChange={(o) => !o && !saving && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        size="lg"
        title={isNew ? t("internetp.rule.addTitle") : t("internetp.rule.editTitle")}
        description={t("internetp.rule.description")}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <datalist id={appsId}>
            {apps.map((a) => (
              <option key={a.pkg} value={a.pkg}>
                {a.label}
              </option>
            ))}
          </datalist>
          <ol className="grid min-w-0 gap-2">
            {draft.conditions.map((c, i) => {
              const hint = hintKeys[c.kind]
              return (
                <li key={c.key} className="grid min-w-0 gap-1">
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    {i > 0 ? <span className="text-2xs text-muted-foreground">{t("internetp.rule.and")}</span> : null}
                    <Select
                      value={c.kind}
                      onValueChange={(v) => {
                        const k = CONDITION_KINDS.find((x) => x === v)
                        if (k) setCondition(i, fresh(k))
                      }}
                    >
                      <SelectTrigger aria-label={t("internetp.rule.kind", { number: i + 1 })} className="w-40" />
                      <SelectContent>
                        {CONDITION_KINDS.map((k) => (
                          <SelectItem key={k} value={k}>
                            {t(whenKeys[k])}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <ValueEditor
                      condition={c}
                      profiles={profiles}
                      appsId={appsId}
                      invalid={bad.has(i)}
                      onChange={(value) => setCondition(i, { kind: c.kind, value })}
                    />
                    <IconButton
                      size="sm"
                      label={t("internetp.rule.removeCondition", { number: i + 1 })}
                      disabled={draft.conditions.length <= 1}
                      onClick={() => setDraft((d) => ({ ...d, conditions: d.conditions.filter((_, k) => k !== i) }))}
                    >
                      <Trash2 aria-hidden />
                    </IconButton>
                  </div>
                  {bad.has(i) ? (
                    <span className="text-xs text-danger">{t("internetp.rule.invalid")}</span>
                  ) : hint ? (
                    <span className="text-xs text-muted-foreground">{t(hint)}</span>
                  ) : null}
                </li>
              )
            })}
          </ol>
          <div>
            <Button
              type="button"
              size="sm"
              disabled={draft.conditions.length >= MAX_CONDITIONS}
              onClick={() =>
                setDraft((d) => ({
                  ...d,
                  conditions: [...d.conditions, { ...fresh("domain"), key: nextKey(d.conditions) }],
                }))
              }
            >
              <Plus aria-hidden />
              {t("internetp.rule.addCondition")}
            </Button>
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="text-sm">{t("internetp.rule.sendTo")}</span>
            <ExitPicker
              label={t("internetp.rule.sendTo")}
              exits={exits}
              value={draft.exit}
              onValueChange={(exit) => setDraft((d) => ({ ...d, exit }))}
            />
          </div>
          <Field label={t("internetp.rule.note")}>
            <Input
              value={draft.note}
              maxLength={MAX_NOTE}
              dir="auto"
              onChange={(e) => {
                const note = e.currentTarget.value
                setDraft((d) => ({ ...d, note }))
              }}
            />
          </Field>
          <label className="flex items-center justify-between gap-2 text-sm">
            {t("internetp.rule.enabled")}
            <Switch
              aria-label={t("internetp.rule.enabled")}
              checked={draft.enabled}
              onCheckedChange={(enabled) => setDraft((d) => ({ ...d, enabled }))}
            />
          </label>
          {place && spot !== undefined && (
            <>
              <div className="flex min-h-11 min-w-0 items-center justify-between gap-3 text-sm">
                <span role="status">{t("internetp.rule.place", { place: spot + 1, count: place.count })}</span>
                <span className="flex">
                  <IconButton
                    label={kit.routingRuleEditor.moveUp(place.at + 1)}
                    disabled={spot === 0}
                    onClick={() => setSpot(spot - 1)}
                  >
                    <ArrowUp aria-hidden />
                  </IconButton>
                  <IconButton
                    label={kit.routingRuleEditor.moveDown(place.at + 1)}
                    disabled={spot === place.count - 1}
                    onClick={() => setSpot(spot + 1)}
                  >
                    <ArrowDown aria-hidden />
                  </IconButton>
                </span>
              </div>
              <div>
                <Button type="button" variant="danger-ghost" disabled={saving} onClick={() => setDeleting(true)}>
                  {t("internetp.rule.delete")}
                </Button>
              </div>
              {deleting && (
                <DeleteQuestion
                  title={t("internetp.rule.deleteQuestion")}
                  text={t("internetp.rule.deleteText")}
                  onClose={() => setDeleting(false)}
                  onConfirm={onDelete}
                />
              )}
            </>
          )}
          <ErrorNote text={error} />
          <div className="flex justify-end gap-2 max-md:*:flex-1">
            <Button type="button" disabled={saving} onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" loading={saving}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
