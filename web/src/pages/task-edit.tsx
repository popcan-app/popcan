import {
  Button,
  Dialog,
  DialogContent,
  Field,
  Input,
  ScheduleEditor,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Switch,
  Textarea,
  formatTimeInput,
  parseTimeInput,
  toCron,
  validateSchedule,
  type Schedule,
  type ScheduleEvent,
} from "@popcan/ui"
import { useEffect, useState, type ComponentProps } from "react"
import {
  tasksUpdate,
  type DeviceAndroidProfile,
  type Input as TaskInput,
  type SendUsage,
  type Task,
} from "../api/api.gen"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { errorText as errText } from "../lib/act"
import { needsReauth, Reauth } from "../shell/reauth"
import { LimitFields } from "./settings/send-limits"
import { limitsDraft, limitsOf } from "./settings/send-limits-model"
import {
  anchored,
  describeEvery,
  describeSchedule,
  editedTask,
  eventLabel,
  everyDraft,
  everyOf,
  everyPeriods,
  FILE_KINDS,
  FILE_TYPES,
  HOOK_KINDS,
  hookDraft,
  hookLabel,
  hookOf,
  madeBy,
  ofApp,
  periodLabel,
  profileLabel,
  scheduleOf,
  startOf,
  weekdayLabel,
  type EveryAnchor,
  type EveryDraft,
  type EveryPeriod,
  type HookDraft,
  type HookKind,
  type Start,
} from "./tasks-model"
import { usePhoneApps } from "./stash/apps"
import { TaskValues } from "./task-values"
import { valueRows, valuesOf } from "./task-values-model"

export type TaskPart = "what" | "when" | "more" | "limits"

export function partTitle(part: TaskPart, kind: Task["kind"]): string {
  if (part === "when") return t("tasks.when.title")
  if (part === "more") return t("tasks.detail.more")
  if (part === "limits") return t("tasks.send.title")
  return kind === "agent" ? t("tasks.agent.title") : t("tasks.script.title")
}

const EVENTS = ["server-started", "device-started", "apk-installed"] as const
function scheduleEvents(): ScheduleEvent[] {
  return EVENTS.map((id) => ({ id, label: eventLabel(id) }))
}

function inputOf(task: Task): TaskInput {
  return {
    name: task.name,
    kind: task.kind,
    enabled: task.enabled,
    cron: task.cron,
    every: task.every,
    event: task.event,
    hook: task.hook,
    model: task.model === "fast" ? "fast" : undefined,
    ref: task.ref,
    params: task.params,
    prompt: task.prompt,
    profile: task.profile,
    display: task.display,
    leaveOpen: task.leaveOpen,
  }
}

const ANY = "any"
const kindKeys = {
  print: "tasks.hook.file.byPrint",
  download: "tasks.hook.file.byDownload",
  saved: "tasks.hook.file.bySaved",
} as const
const types: readonly { type: string; label: MessageKey }[] = [
  { type: FILE_TYPES.pdf, label: "tasks.hook.type.pdf" },
  { type: FILE_TYPES.image, label: "tasks.hook.type.image" },
  { type: FILE_TYPES.video, label: "tasks.hook.type.video" },
  { type: FILE_TYPES.audio, label: "tasks.hook.type.audio" },
  { type: FILE_TYPES.text, label: "tasks.hook.type.text" },
]

function FileFields({ value, set }: { value: HookDraft; set: (part: Partial<HookDraft>) => void }) {
  const apps = usePhoneApps()
  const known = apps.rows.map((r) => r.app)
  const choices = value.app && !known.includes(value.app) ? [value.app, ...known] : known
  return (
    <>
      <Field label={t("tasks.hook.app.label")}>
        <Select value={value.app || ANY} onValueChange={(app) => set({ app: app === ANY ? "" : app })}>
          <SelectTrigger />
          <SelectContent>
            <SelectItem value={ANY}>{t("tasks.hook.app.any")}</SelectItem>
            {choices.map((app) => (
              <SelectItem key={app} value={app}>
                {apps.nameOf(app)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("tasks.hook.file.by")}>
        <Select
          value={value.kind || ANY}
          onValueChange={(kind) => set({ kind: FILE_KINDS.find((k) => k === kind) ?? "" })}
        >
          <SelectTrigger />
          <SelectContent>
            <SelectItem value={ANY}>{t("tasks.hook.file.byAny")}</SelectItem>
            {FILE_KINDS.map((kind) => (
              <SelectItem key={kind} value={kind}>
                {t(kindKeys[kind])}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("tasks.hook.type.label")}>
        <Select value={value.type || ANY} onValueChange={(type) => set({ type: type === ANY ? "" : type })}>
          <SelectTrigger />
          <SelectContent>
            <SelectItem value={ANY}>{t("tasks.hook.type.any")}</SelectItem>
            {types.map(({ type, label }) => (
              <SelectItem key={type} value={type}>
                {t(label)}
              </SelectItem>
            ))}
            {value.type && !types.some((x) => x.type === value.type) && (
              <SelectItem value={value.type}>{value.type}</SelectItem>
            )}
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("tasks.hook.words.label")} description={t("tasks.hook.words.nameHint")}>
        <Input value={value.words} maxLength={600} dir="auto" onChange={(e) => set({ words: e.target.value })} />
      </Field>
    </>
  )
}

function HookEditor({ value, onChange }: { value: HookDraft; onChange: (d: HookDraft) => void }) {
  const set = (part: Partial<HookDraft>) => onChange({ ...value, ...part })
  return (
    <div className="grid min-w-0 gap-2">
      <Field label={t("tasks.hook.kind.label")}>
        <Select value={value.on} onValueChange={(on) => set({ on: on as HookKind })}>
          <SelectTrigger />
          <SelectContent>
            {HOOK_KINDS.map((k) => (
              <SelectItem key={k} value={k}>
                {hookLabel(k)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      {ofApp(value.on) && (
        <Field label={t("tasks.hook.app.label")} description={t("tasks.hook.app.hint")}>
          <Input
            className="font-mono"
            value={value.app}
            maxLength={255}
            onChange={(e) => set({ app: e.target.value })}
          />
        </Field>
      )}
      {value.on === "file" && <FileFields value={value} set={set} />}
      {value.on !== "app-updated" && value.on !== "file" && (
        <>
          <Field
            label={t("tasks.hook.from.label")}
            description={value.on === "mail" ? t("tasks.hook.from.mailHint") : t("tasks.hook.from.hint")}
          >
            <Input value={value.from} maxLength={2000} dir="auto" onChange={(e) => set({ from: e.target.value })} />
          </Field>
          <Field label={t("tasks.hook.words.label")} description={t("tasks.hook.words.hint")}>
            <Input value={value.words} maxLength={600} dir="auto" onChange={(e) => set({ words: e.target.value })} />
          </Field>
        </>
      )}
      {value.on === "file" ? (
        !hookOf(value) && <p className="text-sm text-muted-foreground">{t("tasks.hook.file.narrow")}</p>
      ) : (
        <p className="text-sm text-muted-foreground">
          {hookOf(value) || ofApp(value.on) ? t("tasks.hook.note") : t("tasks.hook.narrow")}
        </p>
      )}
      {value.on === "mail" && <p className="text-sm text-muted-foreground">{t("tasks.hook.mailNote")}</p>}
    </div>
  )
}

function EveryEditor({
  value,
  kind,
  onChange,
}: {
  value: EveryDraft
  kind: Task["kind"]
  onChange: (d: EveryDraft) => void
}) {
  const set = (part: Partial<EveryDraft>) => onChange({ ...value, ...part })
  return (
    <div className="grid min-w-0 gap-2">
      <Field label={t("tasks.every.periodLabel")}>
        <Select value={value.period} onValueChange={(p) => set({ period: p as EveryPeriod })}>
          <SelectTrigger />
          <SelectContent>
            {everyPeriods(kind).map((p) => (
              <SelectItem key={p} value={p}>
                {periodLabel(p)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      {anchored(value.period) && (
        <Field label={t("tasks.every.anchorLabel")}>
          <Select value={value.anchor} onValueChange={(a) => set({ anchor: a as EveryAnchor })}>
            <SelectTrigger />
            <SelectContent>
              <SelectItem value="spread">{t("tasks.every.anchor.spread")}</SelectItem>
              <SelectItem value="around">{t("tasks.every.anchor.around")}</SelectItem>
              <SelectItem value="window">{t("tasks.every.anchor.window")}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
      )}
      {anchored(value.period) && value.anchor === "around" && (
        <div className="grid min-w-0 grid-cols-2 gap-2">
          {value.period === "weekly" && (
            <Field label={t("tasks.every.day")}>
              <Select value={String(value.day)} onValueChange={(d) => set({ day: Number(d) })}>
                <SelectTrigger />
                <SelectContent>
                  {[1, 2, 3, 4, 5, 6, 0].map((d) => (
                    <SelectItem key={d} value={String(d)}>
                      {weekdayLabel(d)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          )}
          <Field label={t("tasks.every.time")}>
            <Input
              type="time"
              value={formatTimeInput(value.at)}
              onChange={(e) => {
                const at = parseTimeInput(e.target.value)
                if (Number.isFinite(at)) set({ at })
              }}
            />
          </Field>
        </div>
      )}
      <p className="text-sm text-muted-foreground">{describeEvery(value)}</p>
      <p className="text-sm text-muted-foreground">{t("tasks.every.note")}</p>
    </div>
  )
}

type TaskEditorProps = Omit<ComponentProps<typeof TaskFields>, "onDirty" | "shown">

export function TaskEditor(props: TaskEditorProps) {
  const [shown, setShown] = useState(props.task)
  const [dirty, setDirty] = useState(false)
  const next = editedTask(shown, props.task, dirty)
  if (next !== shown) setShown(next)
  return <TaskFields key={shown.updatedAt} {...props} shown={shown} onDirty={setDirty} />
}

function TaskFields({
  task,
  shown,
  refs,
  profiles,
  now,
  zone,
  part,
  usage,
  onSaved,
  onDirty,
  onClose,
}: {
  task: Task
  shown: Task
  refs: string[]
  profiles: readonly DeviceAndroidProfile[]
  now: number
  zone: { offsetMinutes: number; label?: string }
  part: TaskPart
  usage: SendUsage | undefined
  onSaved: (t: Task) => void
  onDirty: (dirty: boolean) => void
  onClose: () => void
}) {
  const [ref, setRef] = useState(shown.ref ?? "")
  const [values, setValues] = useState(() => valueRows(shown.params))
  const [prompt, setPrompt] = useState(shown.prompt ?? "")
  const [profile, setProfile] = useState(String(shown.profile ?? 0))
  const [leaveOpen, setLeaveOpen] = useState(shown.leaveOpen === true)
  const [schedule, setSchedule] = useState<Schedule>(() => scheduleOf(shown))
  const events = scheduleEvents()
  const [start, setStart] = useState<Start>(() => startOf(shown))
  const [every, setEvery] = useState<EveryDraft>(() => everyDraft(shown.every))
  const [hook, setHook] = useState(() => hookDraft(shown.hook))
  const [model, setModel] = useState(shown.model === "fast" ? "fast" : "agent")
  const startOk =
    start === "schedule"
      ? validateSchedule(schedule, EVENTS).length === 0
      : start === "every" || start === "hand" || hookOf(hook) !== undefined
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [limits, setLimits] = useState(() => limitsDraft(shown.sendLimits))
  const fields = JSON.stringify([ref, values, prompt, profile, leaveOpen, schedule, start, every, hook, model, limits])
  const [saved, setSaved] = useState(fields)
  const dirty = fields !== saved
  useEffect(() => onDirty(dirty), [onDirty, dirty])
  const [again, setAgain] = useState(false)
  const sendSet = limitsOf(limits)
  const parsed = valuesOf(values)
  const retyped = task.kind === "script" && JSON.stringify(values) !== JSON.stringify(valueRows(shown.params))
  const ok = { what: true, when: startOk, more: !retyped || parsed.ok, limits: sendSet !== undefined }[part]
  const changes = (): Partial<TaskInput> => {
    if (part === "what") return task.kind === "agent" ? { prompt } : { ref }
    if (part === "limits") return { sendLimits: sendSet }
    if (part === "more") {
      const user = Number(profile)
      return {
        profile: Number.isInteger(user) && user >= 0 && user <= 999 ? user : 0,
        leaveOpen: leaveOpen || undefined,
        model: task.kind === "agent" && model === "fast" ? "fast" : undefined,
        ...(retyped && parsed.ok ? { params: parsed.value } : {}),
      }
    }
    return {
      cron: start !== "schedule" || schedule.kind === "event" ? undefined : toCron(schedule),
      every:
        start === "every"
          ? everyOf(task.kind === "agent" && every.period === "10m" ? { ...every, period: "15m" } : every)
          : undefined,
      event: start === "schedule" && schedule.kind === "event" ? schedule.event : undefined,
      hook: start === "hook" ? hookOf(hook) : undefined,
    }
  }
  const save = () => {
    if (!ok) return
    setBusy(true)
    setError(undefined)
    tasksUpdate({ id: task.id }, { ...inputOf(task), ...changes() })
      .then((next) => {
        setSaved(fields)
        onSaved(next)
        onClose()
      })
      .catch((err: unknown) => (needsReauth(err) ? setAgain(true) : setError(errText(err))))
      .finally(() => setBusy(false))
  }
  const refOptions = ref && !refs.includes(ref) ? [ref, ...refs] : refs
  const profileOptions = [
    { value: "0", label: t("tasks.profile.main") },
    ...profiles
      .filter((p) => p.user > 0)
      .map((p) => ({ value: String(p.user), label: profileLabel(p.user, profiles) })),
  ]
  if (task.profile > 0 && !profileOptions.some((o) => o.value === String(task.profile))) {
    profileOptions.push({ value: String(task.profile), label: profileLabel(task.profile, profiles) })
  }
  return (
    <>
      <Dialog open onOpenChange={(open) => !open && onClose()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={partTitle(part, task.kind)}
          footer={
            <>
              <Button onClick={onClose}>{t("common.action.cancel")}</Button>
              <Button variant="neutral" loading={busy} disabled={!ok} onClick={save}>
                {t("common.action.save")}
              </Button>
            </>
          }
        >
          <div className="grid min-w-0 gap-5 py-2">
            {part === "what" && task.kind === "agent" && (
              <Textarea
                aria-label={t("tasks.agent.instructions")}
                dir="auto"
                rows={8}
                maxLength={4000}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
              />
            )}
            {part === "what" && task.kind === "script" && (
              <>
                <Field label={t("tasks.script.skill")}>
                  <Select value={ref} onValueChange={setRef}>
                    <SelectTrigger />
                    <SelectContent>
                      {refOptions.map((r) => (
                        <SelectItem key={r} value={r}>
                          <span className="font-mono">{r}</span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <p className="text-sm text-muted-foreground">{t("tasks.script.noModel")}</p>
              </>
            )}
            {part === "when" && (
              <>
                <SegmentedControl
                  aria-label={t("tasks.when.mode")}
                  value={start}
                  onValueChange={(v) => setStart(v as Start)}
                >
                  <SegmentedControlItem value="schedule">{t("tasks.when.schedule")}</SegmentedControlItem>
                  <SegmentedControlItem value="every">{t("tasks.when.every")}</SegmentedControlItem>
                  <SegmentedControlItem value="hook">{t("tasks.when.hook")}</SegmentedControlItem>
                  {task.kind === "agent" && (
                    <SegmentedControlItem value="hand">{t("tasks.when.hand")}</SegmentedControlItem>
                  )}
                </SegmentedControl>
                {start === "schedule" && (
                  <ScheduleEditor
                    {...kitProps.scheduleEditor}
                    value={schedule}
                    onValueChange={setSchedule}
                    events={events}
                    now={now}
                    offsetMinutes={zone.offsetMinutes}
                    timeZoneLabel={zone.label}
                    previewCount={4}
                    summary={describeSchedule(schedule)}
                  />
                )}
                {start === "every" && <EveryEditor value={every} kind={task.kind} onChange={setEvery} />}
                {start === "hook" && <HookEditor value={hook} onChange={setHook} />}
                {start === "hand" && <p className="text-sm text-muted-foreground">{t("tasks.when.handNote")}</p>}
              </>
            )}
            {part === "more" && (
              <>
                {task.kind === "agent" && (
                  <Field label={t("tasks.agent.model")}>
                    <Select value={model} onValueChange={setModel}>
                      <SelectTrigger />
                      <SelectContent>
                        <SelectItem value="agent">{t("tasks.agent.modelAgent")}</SelectItem>
                        <SelectItem value="fast">{t("tasks.agent.modelFast")}</SelectItem>
                      </SelectContent>
                    </Select>
                  </Field>
                )}
                <Field label={t("tasks.edit.profile")} description={t("tasks.edit.profileHint")}>
                  <Select value={profile} onValueChange={setProfile}>
                    <SelectTrigger />
                    <SelectContent>
                      {profileOptions.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <Field label={t("tasks.edit.leaveOpen")} description={t("tasks.edit.leaveOpenHint")} layout="row">
                  <Switch checked={leaveOpen} onCheckedChange={setLeaveOpen} />
                </Field>
                {task.kind === "script" && (
                  <TaskValues
                    skill={task.ref?.split("#")[0] ?? ""}
                    rows={values}
                    error={!retyped || parsed.ok ? undefined : parsed.error}
                    onChange={setValues}
                  />
                )}
              </>
            )}
            {part === "limits" && (
              <>
                <p className="text-sm text-muted-foreground">{t("tasks.send.description")}</p>
                <LimitFields draft={limits} usage={usage} onChange={setLimits} />
              </>
            )}
            {(part === "what" || (part === "more" && task.kind === "script")) && task.agent && (
              <p className="min-w-0 text-sm text-muted-foreground">
                {t("tasks.edit.agentNote", { name: madeBy(task) ?? "" })}
              </p>
            )}
            {error && (
              <p role="alert" className="min-w-0 text-sm text-danger">
                {error}
              </p>
            )}
          </div>
        </DialogContent>
      </Dialog>
      <Reauth open={again} onOpenChange={setAgain} onDone={save} />
    </>
  )
}
