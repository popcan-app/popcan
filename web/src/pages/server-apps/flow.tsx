import { Field, Input } from "@popcan/ui"
import { lazy, Suspense, useEffect, useEffectEvent, useRef, useState } from "react"
import { serverAppsList, type ServerAppCheck, type ServerAppDetail, type ServerAppFiles } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { Act } from "../settings/quiet"
import { Column, Lead, Notice, tried } from "./bits"
import { Opening } from "./file"
import { wishFor, type Uses } from "./include-model"
import { install } from "./install"
import { asksName, faultsOf, nameFits, noAccounts, readOverride, sameFiles, withName } from "./model"
import { heldWork, NO_WORK } from "./own-files"
import { serverAppPath } from "./paths"
import { Review } from "./review"
import { SettingsForm } from "./settings"
import { useDesk } from "./use-desk"

const Editor = lazy(() => import("./editor"))

type Stage = "file" | "name" | "answers" | "settings" | "review"

/** A removed app is not checked again: it comes back with the plan it had. */
const kept = (d: ServerAppDetail): ServerAppCheck => ({
  app: d.id,
  title: d.title,
  include: d.include,
  lines: [],
  parts: d.services.map((s) => ({
    name: s.name,
    image: s.image,
    memory: s.memory,
    memoryFrom: s.memoryFrom,
    ports: [],
  })),
  places: d.places,
  plan: d.draft,
  room: { disk: 0, memory: 0 },
  ...(d.seats && { seats: d.seats }),
  secrets: d.secrets,
  unanswered: [],
  web: d.web,
})

function NameForm({
  name,
  note,
  busy,
  onName,
}: {
  name: string
  note: string
  busy: boolean
  onName: (name: string) => void
}) {
  const [value, setValue] = useState(name)
  const [missed, setMissed] = useState(false)
  return (
    <form
      className="grid min-w-0 gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (nameFits(value)) onName(value)
        else setMissed(true)
      }}
    >
      <Lead title={t("serverapps.name.title")}>{note}</Lead>
      <Field
        label={t("serverapps.name.label")}
        description={t("serverapps.name.hint")}
        error={missed && !nameFits(value) ? t("serverapps.name.bad") : undefined}
      >
        <Input
          dir="ltr"
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
      </Field>
      <div>
        <Act type="submit" variant="neutral" loading={busy}>
          {t("serverapps.action.continue")}
        </Act>
      </div>
    </form>
  )
}

function AnswersForm({
  names,
  busy,
  onAnswers,
}: {
  names: readonly string[]
  busy: boolean
  onAnswers: (answers: Record<string, string>) => void
}) {
  const [values, setValues] = useState<Record<string, string>>({})
  return (
    <form
      className="grid min-w-0 gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        onAnswers(Object.fromEntries(names.map((n) => [n, values[n] ?? ""])))
      }}
    >
      <Lead title={t("serverapps.answers.title")}>{t("serverapps.answers.hint")}</Lead>
      {names.map((n) => (
        <Field key={n} label={n}>
          <Input
            dir="auto"
            autoComplete="off"
            value={values[n] ?? ""}
            onChange={(e) => setValues({ ...values, [n]: e.target.value })}
          />
        </Field>
      ))}
      <div>
        <Act type="submit" variant="neutral" loading={busy}>
          {t("serverapps.action.continue")}
        </Act>
      </div>
    </form>
  )
}

const stageOf = (c: ServerAppCheck, taken = false): Stage => {
  if (faultsOf(c).length > 0) return "file"
  if (asksName(c) || taken) return "name"
  if (c.unanswered.length > 0) return "answers"
  return c.plan ? "review" : "file"
}

const NONE: Uses = {}

/** From a file to an app: read it, mend it, answer it, look at it and start it. */
export function Flow({
  first,
  detail,
  at,
  uses: wanted = NONE,
  onDiscard,
}: {
  first: ServerAppFiles
  detail?: ServerAppDetail
  /** Where it begins: with the text of the file, or with what it means */
  at: "file" | "review"
  /** What is switched on or off already */
  uses?: Uses
  onDiscard?: () => void
}) {
  const again = detail?.state === "removed"
  const full = at === "file"
  const desk = useDesk(first, detail, full)
  const { files } = desk
  // An edit of the files of an app is sent whole and takes no choice beside it.
  const whole = Object.keys(desk.edits).length > 0
  const [check, setCheck] = useState<ServerAppCheck | undefined>(() => (again ? kept(detail) : undefined))
  const [stage, setStage] = useState<Stage>(at)
  const [busy, setBusy] = useState(at === "review" && !again)
  const [moved, setMoved] = useState(false)
  const [uses, setUses] = useState(wanted)
  const [seen, setSeen] = useState<Uses | undefined>(again ? wanted : undefined)
  const turn = useRef(0)
  const answered = useRef(wanted)
  const [named, setNamed] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const from = useRef(stage)

  /** To the text of the file: an app that is kept has a page for it, where its work stays. */
  const toText = (now: ServerAppFiles, replace = false) => {
    if (full || !detail) {
      setStage("file")
      return
    }
    if (!sameFiles(now, detail.files)) {
      const { override, answers } = now
      heldWork.change((all) => {
        const work = all[detail.id] ?? NO_WORK
        return { ...all, [detail.id]: { ...work, files: { ...(work.files ?? now), override, answers } } }
      })
    }
    navigate(serverAppPath(detail.id, "file"), replace)
  }
  const goOn = (next: Stage, now: ServerAppFiles) => {
    if (next === "file") toText(now, true)
    else setStage(next)
  }
  const run = async (work: () => Promise<unknown>) => {
    setBusy(true)
    await tried(work)
    setBusy(false)
  }
  const read = async (next: ServerAppFiles, on: Uses) => {
    const mine = ++turn.current
    try {
      const [c, apps] = await Promise.all([desk.ask(next, on), detail ? [] : serverAppsList()])
      if (mine !== turn.current) return
      const taken = apps.some((a) => a.id === c.app && a.state !== "draft")
      setCheck(c)
      setSeen(on)
      answered.current = on
      setNamed(false)
      goOn(stageOf(c, taken), next)
    } catch (e) {
      if (mine !== turn.current) return
      if (detail || codeOf(e) !== "taken") throw e
      setNamed(true)
      setStage("name")
    }
  }
  const look = (next: ServerAppFiles) => {
    desk.change({ files: next })
    setMoved(false)
    const on = whole ? NONE : uses
    setUses(on)
    void run(() => read(next, on))
  }
  const use = (more: Uses) => {
    if (busy) return
    const next = { ...uses, ...more }
    setUses(next)
    setMoved(false)
    void tried(() =>
      read(files, next).catch((e: unknown) => {
        setUses(answered.current)
        throw e
      }),
    )
  }
  const begin = useEffectEvent(() => {
    if (at !== "review" || again) return
    void tried(() => read(first, uses)).then((done) => {
      setBusy(false)
      if (!done) toText(first, true)
    })
  })
  useEffect(() => begin(), [])
  useEffect(() => {
    if (from.current === stage) return
    from.current = stage
    const heading = root.current?.querySelector("h2")
    if (!heading) return
    heading.tabIndex = -1
    heading.focus()
  }, [stage])

  const start = (
    secrets: Record<string, string>,
    yes: boolean,
    machine: string,
    storage: Record<string, string>,
    seat: string,
  ) => {
    if (!check?.plan) return
    void run(async () => {
      const edit = await desk.edit(check.app, files)
      const onKept = () => desk.change({ files, own: {}, folders: [] })
      const sent = {
        check,
        files: { ...files, ...wishFor(uses) },
        detail,
        secrets,
        yes,
        machine,
        storage,
        seat,
        edit,
        onKept,
      }
      const other = await install(sent).catch((e: unknown) => {
        if (edit && codeOf(e) === "changed") {
          desk.reload()
          setStage("file")
        }
        throw e
      })
      if (other) {
        setCheck(other)
        goOn(stageOf(other), files)
        setMoved(true)
        return
      }
      desk.drop()
      navigate(serverAppPath(check.app), Boolean(detail))
    })
  }

  const drawn = () => {
    if (stage === "name")
      return (
        <NameForm
          key={check?.app ?? ""}
          name={check?.app ?? ""}
          busy={busy}
          note={t(named || check?.app ? "serverapps.name.taken" : "serverapps.name.ask")}
          onName={(name) => {
            const override = withName(files.override, name)
            if (override === undefined) toText(files)
            else look({ ...files, override })
          }}
        />
      )
    if (stage === "answers" && check)
      return (
        <AnswersForm
          key={check.unanswered.join()}
          names={check.unanswered}
          busy={busy}
          onAnswers={(answers) => look({ ...files, answers: { ...files.answers, ...answers } })}
        />
      )
    if (stage === "settings" && check)
      return readOverride(files.override) ? (
        <SettingsForm
          app={check.app}
          parts={check.parts}
          web={check.web}
          files={files}
          alone={noAccounts(detail)}
          onFiles={(next) => look(next)}
        />
      ) : (
        <Notice
          title={t("serverapps.settings.byHand")}
          end={<Act onClick={() => toText(files)}>{t("serverapps.settings.toFile")}</Act>}
        />
      )
    if (stage === "review" && check?.plan)
      return (
        <Review
          check={check}
          plan={check.plan}
          files={files}
          detail={detail}
          edited={desk.dirty}
          uses={uses}
          old={seen !== uses}
          onUse={again || whole ? undefined : use}
          moved={moved}
          busy={busy}
          onStart={start}
          onSettings={again ? undefined : () => setStage("settings")}
          onFile={again ? undefined : () => toText(files)}
          onDiscard={onDiscard}
        />
      )
    if (stage === "review")
      return (
        <p role="status" className="text-sm text-muted-foreground">
          {t("serverapps.add.checking")}
        </p>
      )
    return (
      <Suspense fallback={<Opening />}>
        <Editor
          desk={desk}
          first={first}
          checked={detail?.checked !== undefined}
          boxed={!full}
          busy={busy}
          found={check}
          label={t(detail ? "serverapps.file.changed" : "serverapps.add.check")}
          onCheck={() => look(files)}
        />
      </Suspense>
    )
  }
  if (stage === "file" && full) return <div className="size-full min-h-0">{drawn()}</div>
  const page = (
    <div ref={root} className="grid min-w-0 gap-8">
      {drawn()}
    </div>
  )
  return full ? <Column>{page}</Column> : page
}
