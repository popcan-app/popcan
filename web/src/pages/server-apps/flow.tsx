import { Field, Input } from "@popcan/ui"
import { useEffect, useEffectEvent, useRef, useState } from "react"
import {
  serverAppsApply,
  serverAppsCheck,
  serverAppsDraftPut,
  serverAppsList,
  type ServerAppCheck,
  type ServerAppDetail,
  type ServerAppFiles,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { Act } from "../settings/quiet"
import { Lead, Notice, tried } from "./bits"
import { Faults, FileForm } from "./file"
import { asksName, faultsOf, nameFits, readOverride, sameFiles, withName } from "./model"
import { serverAppPath } from "./paths"
import { Review } from "./review"
import { SettingsForm } from "./settings"

type Stage = "file" | "name" | "answers" | "settings" | "review"

/** A removed app is not checked again: it comes back with the plan it had. */
const kept = (d: ServerAppDetail): ServerAppCheck => ({
  app: d.id,
  title: d.title,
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

/** From a file to an app: read it, mend it, answer it, look at it and start it. */
export function Flow({
  first,
  detail,
  at,
  onDiscard,
}: {
  first: ServerAppFiles
  detail?: ServerAppDetail
  /** Where it begins: with the text of the file, or with what it means */
  at: "file" | "review"
  onDiscard?: () => void
}) {
  const again = detail?.state === "removed"
  const [files, setFiles] = useState(first)
  const [check, setCheck] = useState<ServerAppCheck | undefined>(() => (again ? kept(detail) : undefined))
  const [stage, setStage] = useState<Stage>(at)
  const [busy, setBusy] = useState(at === "review" && !again)
  const [moved, setMoved] = useState(false)
  const [named, setNamed] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const from = useRef(stage)

  const run = async (work: () => Promise<unknown>) => {
    setBusy(true)
    await tried(work)
    setBusy(false)
  }
  const read = async (next: ServerAppFiles) => {
    try {
      const [c, apps] = await Promise.all([
        serverAppsCheck({ ...next, app: detail?.id }),
        detail ? [] : serverAppsList(),
      ])
      const taken = apps.some((a) => a.id === c.app && a.state !== "draft")
      setCheck(c)
      setNamed(false)
      setStage(stageOf(c, taken))
    } catch (e) {
      if (detail || codeOf(e) !== "taken") throw e
      setNamed(true)
      setStage("name")
    }
  }
  const look = (next: ServerAppFiles) => {
    setFiles(next)
    setMoved(false)
    void run(() => read(next))
  }
  const begin = useEffectEvent(() => {
    if (at !== "review" || again) return
    void tried(() => read(first)).then((done) => {
      setBusy(false)
      if (!done) setStage("file")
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

  const start = (secrets: Record<string, string>, yes: boolean, machine: string) => {
    const plan = check?.plan
    if (!plan) return
    void run(async () => {
      if (!again) {
        const have = detail?.draft?.hash === plan.hash && sameFiles(detail.files, files)
        const put = have ? check : await serverAppsDraftPut({ app: check.app }, files)
        if (put.plan?.hash !== plan.hash || put.plan.needsOwner !== plan.needsOwner) {
          setCheck(put)
          setStage(stageOf(put))
          setMoved(true)
          return
        }
      }
      await serverAppsApply(
        { app: check.app },
        {
          plan: plan.hash,
          ...(yes && { yes }),
          ...(again && { again }),
          ...(machine && { machine }),
          ...(Object.keys(secrets).length > 0 && { secrets }),
        },
      )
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
            if (override === undefined) setStage("file")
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
          onFiles={(next) => look(next)}
        />
      ) : (
        <Notice
          title={t("serverapps.settings.byHand")}
          end={<Act onClick={() => setStage("file")}>{t("serverapps.settings.toFile")}</Act>}
        />
      )
    if (stage === "review" && check?.plan)
      return (
        <Review
          key={check.plan.hash}
          check={check}
          plan={check.plan}
          files={files}
          detail={detail}
          moved={moved}
          busy={busy}
          onStart={start}
          onSettings={again ? undefined : () => setStage("settings")}
          onFile={again ? undefined : () => setStage("file")}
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
      <>
        <Lead title={detail ? t("serverapps.file.edit") : t("serverapps.add.lead")}>
          {!detail && t("serverapps.add.hint")}
        </Lead>
        {check && <Faults check={check} files={files} />}
        <FileForm
          files={files}
          onFiles={(next) => {
            setFiles(next)
            setCheck(undefined)
          }}
          own={Boolean(detail) || Boolean(files.override)}
          busy={busy}
          label={t(detail ? "serverapps.file.changed" : "serverapps.add.check")}
          onCheck={() => look(files)}
        />
      </>
    )
  }
  return (
    <div ref={root} className="grid min-w-0 gap-8">
      {drawn()}
    </div>
  )
}
