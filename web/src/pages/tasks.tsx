import {
  Button,
  DataTable,
  Dialog,
  DialogContent,
  Empty,
  Field,
  Input,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  KindPicker,
  LoadError,
  Meter,
  PhoneLayout,
  RunStrip,
  RunTimeline,
  ScheduleEditor,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Switch,
  Tag,
  TaskDetail,
  TaskRow,
  TaskStatusPill,
  TextButton,
  Textarea,
  formatRunDuration,
  formatTimeInput,
  toCron,
  parseTimeInput,
  validateSchedule,
  type DataTableColumn,
  type Schedule,
  type ScheduleEvent,
  type TaskKind,
} from "@popcan/ui"
import { Bot, ListChecks, Play, Plus, RefreshCw, Smartphone, Square } from "lucide-react"
import { useEffect, useState, type ComponentProps, type ReactNode } from "react"
import {
  agentChatCancel,
  agentChats,
  devicesProfilesList,
  runsCancel,
  runsList,
  sendLimits,
  settingsList,
  skillsList,
  tasksCreate,
  tasksDelete,
  tasksEnable,
  tasksList,
  tasksRun,
  tasksUpdate,
  tasksZone,
  usageGet,
  type DeviceAndroidProfile,
  type Filter as HookFilter,
  type Input as TaskInput,
  type SendUsage,
  type Skill,
  type Task,
} from "../api/api.gen"
import { t, type MessageKey } from "../i18n"
import { ConfirmDelete } from "../lib/confirm-delete"
import { formText } from "../lib/form"
import { when } from "../lib/format"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { useAskedRun, withAskedRun } from "../shell/asked-run"
import { RUN_QUERY } from "../shell/tasks"
import { WatchRun } from "../shell/watch-run"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { settingMap } from "./agent-model"
import { stepsLabel } from "./agent-policy-model"
import { LimitFields, LimitNote } from "./send-limits"
import { limitsDraft, limitsOf } from "./send-limits-model"
import { money, tokens } from "./usage-model"
import {
  anchored,
  budgetOf,
  describeEvery,
  describeHook,
  describeSchedule,
  describeStart,
  HOOK_KINDS,
  eventLabel,
  everyDraft,
  editedTask,
  everyOf,
  everyPeriods,
  hookDraft,
  hookLabel,
  hookOf,
  madeBy,
  newTask,
  ofApp,
  parseParams,
  periodLabel,
  profileLabel,
  rowSchedule,
  runOfChat,
  runOfSkill,
  scheduleOf,
  taskPath,
  taskRoute,
  sourceOf,
  startOf,
  statusNote,
  taskStatus,
  took,
  weekdayLabel,
  zoneLabel,
  type EveryAnchor,
  type EveryDraft,
  type EveryPeriod,
  type HookDraft,
  type HookKind,
  type RunView,
  type Start,
  type TaskBudget,
} from "./tasks-model"
import { kitProps } from "../i18n/kit.gen"
import type { RouteProps } from "../routes"

type Filter = "all" | TaskKind

const EVENTS = ["server-started", "device-started", "apk-installed"] as const
const browserOffset = -new Date().getTimezoneOffset()

function scheduleEvents(): ScheduleEvent[] {
  return EVENTS.map((id) => ({ id, label: eventLabel(id) }))
}

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function approvedRefs(skills: readonly Skill[] | undefined): string[] {
  const out: string[] = []
  for (const s of skills ?? [])
    for (const f of s.functions) if (f.status === "approved" && !f.view) out.push(`${s.slug}#${f.name}`)
  return out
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
  }
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid min-w-0 content-start gap-1.5 pt-0.5">
      <h3 className="truncate text-2xs font-semibold text-muted-foreground">{title}</h3>
      {children}
    </section>
  )
}

function BudgetRow({ budget }: { budget: TaskBudget }) {
  const text = t("tasks.budget.tokens", { used: tokens(budget.tokensToday), max: tokens(budget.dailyBudget) })
  return (
    <div className="grid min-w-0 gap-1.5 border-t border-border p-2.5 text-sm">
      <div className="flex min-w-0 justify-between gap-2.5">
        <span className="min-w-0 truncate">{t("tasks.budget.today")}</span>
        <span className="min-w-0 truncate tabular-nums">{text}</span>
      </div>
      <Meter
        label={t("tasks.budget.today")}
        value={Math.min(budget.tokensToday, budget.dailyBudget)}
        max={budget.dailyBudget}
        valueText={text}
        tone="agent"
      />
    </div>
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
      {value.on !== "app-updated" && (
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
      <p className="text-sm text-muted-foreground">
        {hookOf(value) || ofApp(value.on) ? t("tasks.hook.note") : t("tasks.hook.narrow")}
      </p>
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

function SkillHook({ task, slug, hook }: { task: Task; slug: string; hook?: HookFilter }) {
  return (
    <div className="grid min-w-0 gap-3">
      <KeyValueList>
        <KeyValueRow label={t("tasks.script.title")} value={task.ref ?? ""} />
        <KeyValueRow label={t("tasks.when.title")} value={hook ? describeHook(hook) : ""} />
      </KeyValueList>
      <p className="min-w-0 text-sm text-muted-foreground">{t("tasks.edit.skillNote", { slug })}</p>
    </div>
  )
}

type TaskEditorProps = Omit<ComponentProps<typeof TaskFields>, "onDirty" | "shown">

function TaskEditor(props: TaskEditorProps) {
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
  budget,
  risky,
  usage,
  onSaved,
  onDirty,
}: {
  task: Task
  shown: Task
  refs: string[]
  profiles: readonly DeviceAndroidProfile[]
  now: number
  zone: { offsetMinutes: number; label?: string }
  budget?: TaskBudget
  risky?: MessageKey
  usage: SendUsage | undefined
  onSaved: (t: Task) => void
  onDirty: (dirty: boolean) => void
}) {
  const [ref, setRef] = useState(shown.ref ?? "")
  const [params, setParams] = useState(shown.params === undefined ? "" : JSON.stringify(shown.params, null, 2))
  const [prompt, setPrompt] = useState(shown.prompt ?? "")
  const [profile, setProfile] = useState(String(shown.profile ?? 0))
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
  const file = sourceOf(task)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [limits, setLimits] = useState(() => limitsDraft(shown.sendLimits))
  const fields = JSON.stringify([ref, params, prompt, profile, schedule, start, every, hook, model, limits])
  const [saved, setSaved] = useState(fields)
  const dirty = fields !== saved
  useEffect(() => onDirty(dirty), [onDirty, dirty])
  const [again, setAgain] = useState(false)
  const sendSet = limitsOf(limits)
  const parsed = parseParams(params)
  const save = () => {
    if (!parsed.ok) {
      setError(t("tasks.edit.badParams"))
      return
    }
    if (!sendSet) return
    const profileNum = Number(profile)
    const body: TaskInput = {
      ...inputOf(task),
      ref: task.kind === "script" ? ref : undefined,
      params: task.kind === "script" ? parsed.value : undefined,
      prompt: task.kind === "agent" ? prompt : undefined,
      profile: Number.isInteger(profileNum) && profileNum >= 0 && profileNum <= 999 ? profileNum : 0,
      cron: start !== "schedule" || schedule.kind === "event" ? undefined : toCron(schedule),
      every:
        start === "every"
          ? everyOf(task.kind === "agent" && every.period === "10m" ? { ...every, period: "15m" } : every)
          : undefined,
      event: start === "schedule" && schedule.kind === "event" ? schedule.event : undefined,
      hook: start === "hook" ? hookOf(hook) : undefined,
      model: task.kind === "agent" && model === "fast" ? "fast" : undefined,
      sendLimits: sendSet,
    }
    setBusy(true)
    setError(undefined)
    tasksUpdate({ id: task.id }, body)
      .then((next) => {
        setSaved(fields)
        onSaved(next)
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
    <div className="grid min-w-0 gap-3">
      <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(16.25rem,100%),1fr))] gap-x-4.5 gap-y-3">
        <Section title={task.kind === "agent" ? t("tasks.agent.title") : t("tasks.script.title")}>
          {task.kind === "agent" ? (
            <>
              <Textarea
                aria-label={t("tasks.agent.instructions")}
                dir="auto"
                rows={5}
                maxLength={4000}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
              />
              <Field label={t("tasks.agent.model")}>
                <Select value={model} onValueChange={setModel}>
                  <SelectTrigger />
                  <SelectContent>
                    <SelectItem value="agent">{t("tasks.agent.modelAgent")}</SelectItem>
                    <SelectItem value="fast">{t("tasks.agent.modelFast")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <KeyValueList className="mt-0.5">
                <KeyValueRow label={t("tasks.agent.agent")} value={t("tasks.agent.builtIn")} />
                {risky !== undefined && <KeyValueRow label={t("tasks.agent.risky")} value={t(risky)} />}
                {budget && (
                  <KeyValueRow
                    label={t("tasks.budget.task")}
                    value={t("tasks.budget.taskValue", {
                      cost: money(budget.taskCost),
                      tokens: tokens(budget.taskTokens),
                    })}
                  />
                )}
                {budget && budget.dailyBudget > 0 && <BudgetRow budget={budget} />}
              </KeyValueList>
            </>
          ) : (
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
              <Field label={t("tasks.script.parameters")} error={parsed.ok ? undefined : t("tasks.edit.badParams")}>
                <Textarea
                  className="font-mono"
                  rows={4}
                  maxLength={8000}
                  value={params}
                  placeholder="{}"
                  onChange={(e) => setParams(e.target.value)}
                />
              </Field>
              <p className="text-sm text-muted-foreground">{t("tasks.script.noModel")}</p>
            </>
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
        </Section>
        <Section title={t("tasks.when.title")}>
          <SegmentedControl aria-label={t("tasks.when.mode")} value={start} onValueChange={(v) => setStart(v as Start)}>
            <SegmentedControlItem value="schedule">{t("tasks.when.schedule")}</SegmentedControlItem>
            <SegmentedControlItem value="every">{t("tasks.when.every")}</SegmentedControlItem>
            <SegmentedControlItem value="hook">{t("tasks.when.hook")}</SegmentedControlItem>
            {task.kind === "agent" && <SegmentedControlItem value="hand">{t("tasks.when.hand")}</SegmentedControlItem>}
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
        </Section>
      </div>
      <Section title={t("tasks.send.title")}>
        <p className="text-sm text-muted-foreground">{t("tasks.send.description")}</p>
        <LimitFields draft={limits} usage={usage} onChange={setLimits} />
      </Section>
      {task.agent && (
        <p className="min-w-0 text-sm text-muted-foreground">
          {t("tasks.edit.agentNote", { name: madeBy(task) ?? "" })}
        </p>
      )}
      {file?.kind === "file" && (
        <p className="min-w-0 text-sm text-muted-foreground">
          {t("tasks.edit.fileNote", { path: `tasks/${file.slug}/TASK.md` })}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Button variant="primary" disabled={busy || !parsed.ok || !startOk || !sendSet} onClick={save}>
          {t("common.action.save")}
        </Button>
        {error && (
          <p role="alert" className="min-w-0 text-sm text-danger">
            {error}
          </p>
        )}
      </div>
      <Reauth open={again} onOpenChange={setAgain} onDone={save} />
    </div>
  )
}

function runColumns(kind: TaskKind, runId: string | undefined, onOpen: (id: string) => void, now: number) {
  const cols: DataTableColumn<RunView>[] = [
    {
      id: "run",
      header: t("tasks.runs.column.run"),
      mono: true,
      cell: (run) => (
        <TextButton
          tone="inherit"
          truncate
          aria-label={t("tasks.runs.open", { id: run.id })}
          aria-current={run.id === runId ? "true" : undefined}
          onClick={() => onOpen(run.id)}
        >
          {run.id}
        </TextButton>
      ),
    },
    {
      id: "started",
      header: t("tasks.runs.column.started"),
      cell: (run) => <span className="tabular-nums">{when(run.startedAt, now)}</span>,
    },
    {
      id: "took",
      header: t("tasks.runs.column.took"),
      align: "end",
      cell: (run) => <span className="tabular-nums">{formatRunDuration(took(run, now))}</span>,
    },
  ]
  if (kind === "agent") {
    cols.push({
      id: "tokens",
      header: t("tasks.run.tokens.title"),
      align: "end",
      cell: (run) => <span className="tabular-nums">{((run.input ?? 0) + (run.output ?? 0)).toLocaleString()}</span>,
    })
  }
  cols.push({
    id: "result",
    header: t("tasks.runs.column.result"),
    cell: (run) => <TaskStatusPill {...kitProps.taskStatusPill} status={run.status} />,
  })
  return cols
}

const RunsTable = DataTable<RunView>

function RunInspector({
  run,
  kind,
  offsetMinutes,
  onStop,
  onAgain,
}: {
  run: RunView
  kind: TaskKind
  offsetMinutes: number
  onStop: () => void
  onAgain?: () => void
}) {
  return (
    <div className="grid min-w-0 content-start">
      <div className="sticky top-0 z-10 flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border bg-background/88 px-3 py-1.5 backdrop-blur-sm">
        <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("tasks.run.title", { id: run.id })}</h2>
        <TaskStatusPill {...kitProps.taskStatusPill} status={run.status} />
      </div>
      {run.event && (
        <InspectorGroup>
          <KeyValueList>
            <KeyValueRow label={t("tasks.run.startedBy")} value={hookLabel(run.event)} />
          </KeyValueList>
        </InspectorGroup>
      )}
      {run.steps.length > 0 && (
        <InspectorGroup>
          <RunTimeline {...kitProps.runTimeline} steps={run.steps} offsetMinutes={offsetMinutes} />
        </InspectorGroup>
      )}
      {run.error && (
        <InspectorGroup>
          <p role="status" className="text-sm text-danger" dir="auto">
            {run.error}
          </p>
        </InspectorGroup>
      )}
      {run.continuedAs && (
        <InspectorGroup>
          <p className="text-sm text-muted-foreground">{t("tasks.run.continued")}</p>
        </InspectorGroup>
      )}
      {kind === "agent" && (
        <InspectorGroup title={t("tasks.run.tokens.title")}>
          <KeyValueList>
            <KeyValueRow label={t("tasks.run.tokens.input")} value={(run.input ?? 0).toLocaleString()} />
            <KeyValueRow label={t("tasks.run.tokens.output")} value={(run.output ?? 0).toLocaleString()} />
          </KeyValueList>
        </InspectorGroup>
      )}
      <InspectorGroup>
        <div className="flex min-w-0 flex-wrap gap-2">
          <WatchRun id={run.id} />
          {run.status === "running" || run.status === "queued" || run.status === "waiting" ? (
            <Button variant="danger-ghost" onClick={onStop}>
              <Square aria-hidden />
              <span className="truncate">{t("common.action.stop")}</span>
            </Button>
          ) : (
            onAgain && (
              <Button onClick={onAgain}>
                <RefreshCw aria-hidden />
                <span className="truncate">{t("tasks.run.runAgain")}</span>
              </Button>
            )
          )}
        </div>
      </InspectorGroup>
    </div>
  )
}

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
            setError(errText(err))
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
      <Section title={t("tasks.send.title")}>
        <p className="text-sm text-muted-foreground">{t("tasks.send.description")}</p>
        <LimitFields draft={limits} usage={undefined} onChange={setLimits} />
      </Section>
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

function NewTaskDialog({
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

function TaskWaiting({ waiting }: { waiting: SendUsage["waiting"] }) {
  const first = waiting[0]
  if (!first) return null
  return (
    <div className="mb-3 grid min-w-0 justify-items-start gap-2">
      <LimitNote limit={first.limit} />
      <Button size="sm" variant="primary" onClick={() => navigate(`/inbox/${encodeURIComponent(first.item)}`)}>
        {t("tasks.send.openRequest")}
      </Button>
      {waiting.length > 1 && (
        <p className="text-sm text-muted-foreground">{t("tasks.send.waiting", { count: waiting.length })}</p>
      )}
    </div>
  )
}

const listIcon = <ListChecks aria-hidden />

const setSelectedId = (id: string | undefined) => navigate(taskPath(id))

export default function TasksPage({ match }: RouteProps) {
  const now = useNow(15_000)
  const [filter, setFilter] = useState<Filter>("all")
  const selectedId = taskRoute(match.params.id)
  const [runId, setRunId] = useAskedRun(match.query)
  const [newOpen, setNewOpen] = useState(false)
  const [actionError, setActionError] = useState<string>()
  const list = useQuery("tasks", () => tasksList(), 15_000)
  const skills = useQuery("skills", () => skillsList())
  const zoneQuery = useQuery("tasks-zone", () => tasksZone(), 300_000)
  const usage = useQuery("tasks-usage", () => usageGet({ days: 1 }), 60_000)
  const settings = useQuery("tasks-settings", () => settingsList(), 60_000)
  const profiles = useQuery(
    "tasks-profiles",
    () => devicesProfilesList().catch(() => [] as DeviceAndroidProfile[]),
    60_000,
  )
  const profileList = profiles.data ?? []
  const zone = {
    offsetMinutes: zoneQuery.data?.offsetMinutes ?? browserOffset,
    label: zoneLabel(zoneQuery.data),
  }
  const refs = approvedRefs(skills.data)
  const all = list.data ?? []
  const shown = all.filter((x) => filter === "all" || x.kind === filter)
  const task = all.find((x) => x.id === selectedId) ?? shown[0]
  const runs = useQuery(
    `task-runs:${task?.id ?? ""}:${task?.kind ?? ""}:${match.query.get(RUN_QUERY) ?? ""}`,
    async (): Promise<RunView[]> => {
      if (!task) return []
      if (task.kind === "script") {
        const latest = runsList({ task: task.id, limit: 30 })
        return (await withAskedRun(latest, match.query, (r) => r.taskId === task.id)).map(runOfSkill)
      }
      return (await agentChats({ limit: 200 }))
        .filter((c) => c.source === "task" && c.taskId === task.id)
        .slice(0, 30)
        .map(runOfChat)
    },
    5000,
  )
  const send = useQuery(
    `task-send:${task?.id ?? ""}`,
    async () => (task ? sendLimits({ task: task.id }) : undefined),
    10_000,
  )
  const runList = runs.data ?? []
  const run = runList.find((r) => r.id === runId) ?? runList[0]

  const act = (p: Promise<unknown>) => {
    setActionError(undefined)
    p.then(() => {
      list.reload()
      runs.reload()
    }).catch((err: unknown) => setActionError(errText(err)))
  }

  const fromSkill = task && sourceOf(task)?.kind === "skill" ? sourceOf(task)?.slug : undefined
  // A function that gets an event cannot run without one.
  const byHand = task !== undefined && !(task.kind === "script" && task.hook)
  const note = task && statusNote(task.lastStatus)
  const resting = task?.restUntil !== undefined && task.restUntil * 1000 > now ? task.restUntil : undefined

  const active = all.filter((x) => x.enabled).length
  const running = all.filter((x) => x.lastStatus === "running").length
  const inspector =
    task && run ? (
      <RunInspector
        run={run}
        kind={task.kind}
        offsetMinutes={zone.offsetMinutes}
        onStop={() => act(task.kind === "script" ? runsCancel({ id: run.id }) : agentChatCancel({ id: run.id }))}
        onAgain={byHand ? () => act(tasksRun({ id: task.id })) : undefined}
      />
    ) : undefined

  return (
    <PageShell
      section="tasks"
      title={t("tasks.page.title")}
      tabs={{
        label: t("tasks.filter.label"),
        value: filter,
        onChange: (v) => setFilter(v as Filter),
        items: [
          { id: "all", label: t("common.filter.all") },
          { id: "script", label: t("tasks.filter.scripts") },
          { id: "agent", label: t("tasks.filter.agents") },
        ],
      }}
      actions={[
        {
          id: "new",
          label: t("tasks.page.new"),
          icon: <Plus aria-hidden />,
          variant: "primary",
          onSelect: () => setNewOpen(true),
        },
      ]}
      inspector={inspector}
      inspectorLabel={t("tasks.page.inspectorLabel")}
      status={<span className="tabular-nums">{t("tasks.page.status", { active, running })}</span>}
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={selectedId ? "detail" : "list"}
        onBack={() => setSelectedId(undefined)}
        listWidth="min(20rem,45%)"
        listLabel={t("tasks.list.label")}
        detailLabel={task?.name ?? t("tasks.detail.empty.title")}
        list={
          <div className="min-w-0 p-1.5">
            {list.error && !list.data ? (
              <LoadError {...kitProps.loadError} onRetry={list.reload} />
            ) : shown.length === 0 && !list.loading ? (
              <Empty
                icon={listIcon}
                title={t("tasks.list.empty.title")}
                description={t("tasks.list.empty.description")}
              />
            ) : (
              <ul className="grid min-w-0 gap-px">
                {shown.map((x) => (
                  <li key={x.id} className="min-w-0">
                    <TaskRow
                      {...kitProps.taskRow}
                      name={x.name}
                      kind={x.kind}
                      schedule={rowSchedule(describeStart(x), x)}
                      next={x.nextAt ? when(x.nextAt, now) : undefined}
                      status={taskStatus(x.lastStatus)}
                      enabled={x.enabled}
                      selected={x.id === task?.id}
                      onClick={() => {
                        setSelectedId(x.id)
                        setRunId(undefined)
                      }}
                    />
                  </li>
                ))}
              </ul>
            )}
          </div>
        }
        detail={
          <div className="min-w-0 px-4.5 py-4">
            {task ? (
              <TaskDetail
                name={task.name}
                kind={task.kind}
                status={taskStatus(task.lastStatus)}
                tags={
                  task.profile > 0 || task.agent || note || resting || fromSkill ? (
                    <>
                      {note ? <Tag>{note}</Tag> : null}
                      {resting ? <Tag>{t("tasks.detail.resting", { time: when(resting, now) })}</Tag> : null}
                      {fromSkill ? (
                        <Tag>
                          <span className="min-w-0 truncate">{t("tasks.detail.fromSkill", { slug: fromSkill })}</span>
                        </Tag>
                      ) : null}
                      {task.agent ? (
                        <Tag>
                          <Bot aria-hidden />
                          <span className="min-w-0 truncate">
                            {t("tasks.detail.madeBy", { name: madeBy(task) ?? "" })}
                          </span>
                        </Tag>
                      ) : null}
                      {task.profile > 0 ? (
                        <Tag>
                          <Smartphone aria-hidden />
                          <span className="min-w-0 truncate">{profileLabel(task.profile, profileList)}</span>
                        </Tag>
                      ) : null}
                    </>
                  ) : undefined
                }
                actions={
                  <>
                    <Switch
                      aria-label={t("tasks.detail.enabled")}
                      checked={task.enabled}
                      onCheckedChange={(on) => act(tasksEnable({ id: task.id }, { enabled: on }))}
                    />
                    {byHand && (
                      <Button
                        variant={task.kind === "agent" ? "agent" : "primary"}
                        onClick={() => act(tasksRun({ id: task.id }))}
                      >
                        <Play aria-hidden />
                        <span className="truncate">{t("tasks.detail.runNow")}</span>
                      </Button>
                    )}
                    {!fromSkill && (
                      <ConfirmDelete
                        key={task.id}
                        question={t("tasks.detail.deleteQuestion")}
                        onConfirm={() => {
                          act(tasksDelete({ id: task.id }))
                          setSelectedId(undefined)
                        }}
                      />
                    )}
                  </>
                }
              >
                {actionError && (
                  <p role="alert" className="text-sm text-danger">
                    {actionError}
                  </p>
                )}
                <TaskWaiting waiting={send.data?.waiting ?? []} />
                {fromSkill ? (
                  <SkillHook task={task} slug={fromSkill} hook={task.hook} />
                ) : (
                  <TaskEditor
                    key={task.id}
                    task={task}
                    refs={refs}
                    profiles={profileList}
                    now={now}
                    zone={zone}
                    budget={task.kind === "agent" ? budgetOf(usage.data, task.id) : undefined}
                    risky={settings.data && stepsLabel(settingMap(settings.data))}
                    usage={send.data}
                    onSaved={() => {
                      list.reload()
                      send.reload()
                    }}
                  />
                )}
                <section className="mt-3 grid min-w-0 gap-2">
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    <h3 className="min-w-0 flex-1 truncate text-2xs font-semibold text-muted-foreground">
                      {t("tasks.runs.title")}
                    </h3>
                    {runList.length > 0 && (
                      <RunStrip
                        {...kitProps.runStrip}
                        label={t("tasks.runs.last", { count: runList.length })}
                        runs={runList.toReversed().map((r, i) => ({
                          id: r.id,
                          status: r.status,
                          label: t("tasks.runs.item", { number: i + 1 }),
                        }))}
                        selectedId={run?.id}
                        onSelect={setRunId}
                      />
                    )}
                  </div>
                  <div className="min-w-0 overflow-hidden rounded-xl border border-border bg-surface">
                    <RunsTable
                      label={t("tasks.runs.title")}
                      columns={runColumns(task.kind, run?.id, setRunId, now)}
                      rows={runList}
                      getRowId={(r) => r.id}
                      selectedIds={run ? [run.id] : []}
                      loading={runs.loading && !runs.data}
                      empty={t("tasks.runs.none")}
                    />
                  </div>
                </section>
              </TaskDetail>
            ) : (
              <Empty
                icon={listIcon}
                title={t("tasks.detail.empty.title")}
                description={t("tasks.detail.empty.description")}
              />
            )}
          </div>
        }
      />
      <NewTaskDialog
        open={newOpen}
        onOpenChange={setNewOpen}
        refs={refs}
        onCreated={(x) => {
          list.reload()
          setSelectedId(x.id)
        }}
      />
    </PageShell>
  )
}
