import { PopcanLogo } from "@popcan/brand"
import { Button, cn, SplitFrame } from "@popcan/ui"
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import {
  agentConnectionCreate,
  agentConnections,
  agreementsDecide,
  agreementsGet,
  backupsKeyGet,
  backupsKeyReveal,
  backupsKeySaved,
  backupsOwnStatus,
  backupsPlanGet,
  backupsPlanPut,
  deviceGet,
  deviceStart,
  linkStatus,
  mailAccountsList,
  numbersOverview,
  settingsList,
  settingsPut,
  setup,
  setupCheck,
  setupProgress,
  setupStep,
  type AgreementOverview,
  type BackupKeyText,
  type Fit,
  type ModelConnection,
  type SetupProgress,
  type StateOutBody,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { ServerCommand, SETUP_COMMAND } from "../../auth/frame"
import { useLinkToken } from "../../auth/link-token"
import { MIN_PASSWORD } from "../../auth/sign-in"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { otherLook, syncLook } from "../../lib/look"
import { navigate, useLocation } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { needsReauth, Reauth } from "../../shell/reauth"
import { settingMap } from "../agent-model"
import { CONSENTS, choiceOf, isStale } from "../agreements-model"
import { told } from "../backups/ask"
import { keyUnsaved } from "../backups-model"
import { presetChanges } from "../settings/agent-policy-model"
import { settingsPath } from "../settings/map"
import { BackupsStep, type Level } from "./backups"
import { TopicDialog, type Reply, type Topic } from "./dialog"
import { Display, shownTheme, useLook, type Theme } from "./display"
import { LanguagesStep, LanguagesTerms, useLanguages } from "./languages"
import { BLANK, draftOf, hasRead, lookOfDraft, rulesRead, unread, type Draft } from "./draft"
import {
  accessChanges,
  answerOf,
  answerOfDraft,
  connectionOf,
  connectionProblem,
  downloaded,
  isListed,
  isServerStep,
  isStepDone,
  isStuck,
  lookChanges,
  missingChanges,
  nextStep,
  openSteps,
  phoneView,
  providerName,
  setupPath,
  staysOff,
  stepName,
  stepOf,
  STEPS,
  type Changes,
  type Look,
  type StepId,
} from "./model"
import { Note, wide } from "./parts"
import { PopcanId, PopcanLine } from "./popcan-id"
import { Restore } from "./restore"
import { Stage, type StageState } from "./stage"
import { StashStep, TodoList, type Todo } from "./steps-end"
import { Agent, Allow, Power, powerWords, type AgentProblem } from "./steps-phone"
import { Access, Services, Welcome, You } from "./steps-start"

const PHONE_MS = 2_000

type Link =
  | { state: "checking" | "used" | "expired" | "unknown" | "failed" }
  | { state: "ok"; fit: Fit | undefined; step: "welcome" | "you" }

interface Data {
  agreements: AgreementOverview
  connections: ModelConnection[]
  newsOn: boolean
  readingOff: boolean
}

async function load(): Promise<Data & { progress: SetupProgress; draft: Draft }> {
  const [progress, settings, agreements, connections, link] = await Promise.all([
    setupProgress(),
    settingsList(),
    agreementsGet(),
    agentConnections().catch(() => []),
    linkStatus().catch(() => undefined),
  ])
  const values = settingMap(settings)
  return {
    progress,
    draft: draftOf(progress, values, agreements),
    agreements,
    connections,
    newsOn: link?.enabled !== false,
    readingOff: values.get("a11y.reading")?.value === "off",
  }
}

/** Records a consent the owner gave here. One whose words this page does not have is never given. */
async function consent(o: AgreementOverview | undefined, id: keyof typeof CONSENTS): Promise<void> {
  const view = o?.consents.find((c) => c.id === id)
  if (!view?.pending) return
  if (view.text !== CONSENTS[id]) throw new Error(t("agreements.error.changed"))
  await agreementsDecide({ consents: [{ id, version: view.version }] })
}

async function write(changes: Changes): Promise<void> {
  if (changes.length === 0) return
  const settings = settingMap(await settingsList())
  for (const [key, value] of missingChanges(changes, settings)) await settingsPut({ key }, { value })
}

/** Turns the phone on. A server that cannot run one yet is no error here: the step of the phone says so. */
async function startPhone(): Promise<void> {
  try {
    await deviceStart()
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 503) throw e
  }
}

function linkProblem(e: unknown): Exclude<Link["state"], "ok" | "checking"> {
  const code = codeOf(e)
  if (code === "link-used") return "used"
  if (code === "link-expired") return "expired"
  return e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 429 ? "unknown" : "failed"
}

function Progress({ step, progress }: { step: StepId; progress: SetupProgress | undefined }) {
  const left = progress ? openSteps(progress).length : 0
  const paused = step === "done" && left > 0
  return (
    <nav aria-label={t("setup.progress")} className="flex min-w-0 items-center gap-3">
      <ol className="flex items-center gap-1.5 max-sm:sr-only">
        {STEPS.map((id) => {
          const now = id === step && !paused
          const done = isStepDone(id, progress)
          return (
            <li key={id} aria-current={id === step ? "step" : undefined}>
              <i
                aria-hidden
                className={cn(
                  "block h-1.5 rounded-full transition-[width] duration-300 motion-reduce:transition-none",
                  now ? "w-6" : "w-1.5",
                  now || done ? "bg-foreground" : "bg-control",
                )}
              />
              <span className="sr-only">
                {stepName(id)}
                {done ? `, ${t("setup.done")}` : ""}
              </span>
            </li>
          )
        })}
      </ol>
      <span className="text-base whitespace-nowrap text-muted-foreground tabular-nums">
        {paused ? t("setup.open", { count: left }) : t("setup.at", { at: STEPS.indexOf(step) + 1, of: STEPS.length })}
      </span>
    </nav>
  )
}

const MAIN = cn(wide, "min-w-40 max-lg:w-full")
const SIDE = cn(wide, "px-4 max-lg:w-full max-lg:text-base")

function DeadLink({
  state,
  stage,
  onRetry,
  onSignIn,
}: {
  state: Link["state"]
  stage: ReactNode
  onRetry: () => void
  onSignIn: () => void
}) {
  const frame = { ...kitProps.splitFrame, step: state, stage, brand: <PopcanLogo size={24} decorative /> }
  if (state === "checking") return <SplitFrame {...frame} title={<span aria-busy>{t("setup.link.checking")}</span>} />
  if (state === "failed")
    return (
      <SplitFrame
        {...frame}
        title={t("auth.off.title")}
        footer={
          <Button variant="neutral" className={MAIN} onClick={onRetry}>
            {t("auth.off.try")}
          </Button>
        }
      />
    )
  if (state === "used")
    return (
      <SplitFrame
        {...frame}
        title={t("setup.link.usedTitle")}
        description={t("setup.link.usedText")}
        footer={
          <Button variant="neutral" className={MAIN} onClick={onSignIn}>
            {t("auth.signIn.submit")}
          </Button>
        }
      >
        <Note>{t("setup.link.usedNote")}</Note>
      </SplitFrame>
    )
  return (
    <SplitFrame
      {...frame}
      title={t(state === "expired" ? "setup.link.expiredTitle" : "setup.link.unknownTitle")}
      description={t(state === "expired" ? "setup.link.expiredText" : "setup.link.unknownText")}
    >
      <div className="grid min-w-0 gap-3">
        <ServerCommand>{SETUP_COMMAND}</ServerCommand>
        <Note>{t("setup.link.nothing")}</Note>
      </div>
    </SplitFrame>
  )
}

const CAN_WAIT: ReadonlySet<StepId> = new Set(["access", "services", "backups", "agent", "allow"])
/** Steps with fields, where Enter goes on. */
const TYPED: ReadonlySet<StepId> = new Set(["you", "agent"])
const BACK: Partial<Record<StepId, StepId>> = {
  access: "languages",
  services: "access",
  backups: "services",
  agent: "backups",
  allow: "agent",
  stash: "allow",
}

/** The first setup. The link the server prints opens it, and an owner comes back to it from Home. */
export default function SetupPage({ session, onSession }: { session: StateOutBody; onSession: () => void }) {
  const owner = session.signedIn
  const location = useLocation()
  const [link, setLink] = useState<Link>(() => ({ state: window.location.hash.length > 1 ? "checking" : "unknown" }))
  const checkLink = useCallback(() => setLink({ state: "checking" }), [])
  const token = useLinkToken(checkLink)
  const [draft, setDraft] = useState<Draft>()
  const [name, setName] = useState(session.name ?? "")
  const [restoring, setRestoring] = useState(false)
  const [level, setLevel] = useState<Level>()
  const [shown, setShown] = useState<BackupKeyText>()
  const [topic, setTopic] = useState<Topic>()
  const [chain, setChain] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ at: "foot" | "field" | AgentProblem["field"]; text: string }>()
  const [again, setAgain] = useState<() => void>()
  const [theme, setTheme] = useState<Theme>(shownTheme)
  const [startTheme] = useState(theme)
  const opener = useRef<HTMLElement | null>(null)
  const main = useRef<HTMLButtonElement>(null)
  const running = useRef(false)
  const saving = useRef(Promise.resolve())

  const data = useQuery(`setup:data:${owner}`, () => (owner ? load() : Promise.resolve(undefined)))
  const live = useQuery(
    `setup:live:${owner}`,
    async () => {
      if (!owner) return undefined
      const [progress, device] = await Promise.all([setupProgress(), deviceGet().catch(() => undefined)])
      return { progress, device }
    },
    PHONE_MS,
  )
  const [left, setLeft] = useState<SetupProgress>()
  const [seenLive, setSeenLive] = useState(live.data)
  if (live.data !== seenLive) {
    setSeenLive(live.data)
    setLeft(undefined)
  }
  const progress = left ?? live.data?.progress ?? data.data?.progress
  const now = useNow(PHONE_MS)

  if (owner && data.data && !draft) setDraft(data.data.draft)
  const d = draft ?? BLANK
  useLook(owner && !draft ? undefined : lookOfDraft(draft))

  useEffect(() => {
    if (owner || !token || link.state !== "checking") return undefined
    let gone = false
    setupCheck({ token, purpose: "setup" }).then(
      (r) => !gone && setLink(r.ok ? { state: "ok", fit: r.server, step: "welcome" } : { state: "unknown" }),
      (e: unknown) => !gone && setLink({ state: linkProblem(e) }),
    )
    return () => {
      gone = true
    }
  }, [owner, token, link.state])

  const phone = progress?.phone
  const movedAt = phone?.download?.movedAt
  const [moved, setMoved] = useState({ at: movedAt, seen: now })
  if (moved.at !== movedAt) setMoved({ at: movedAt, seen: now })
  const view = owner ? phoneView(phone, live.data?.device, now - moved.seen) : "off"
  const fit = link.state === "ok" ? link.fit : undefined
  const step: StepId = owner
    ? (stepOf(location) ?? (progress ? (openSteps(progress)[0] ?? "done") : "languages"))
    : link.state === "ok"
      ? link.step
      : "welcome"
  const speech = useLanguages(owner && step === "languages")

  const set = (change: Partial<Draft>) => {
    setError(undefined)
    setDraft({ ...d, ...change })
  }
  const stage: StageState = {
    fits: fit?.ok !== false,
    name: d.name || name,
    typed: d.password.length,
    profiles: d.profiles,
    large: lookOfDraft(d).large,
    google: d.services.microg,
    store: d.services.store,
    agent: d.agent.kind !== "none",
    ask: d.ask !== false,
    traffic: d.traffic,
    grants: d.grants,
    stash: d.stash,
    phone: view,
    percent: downloaded(phone?.download),
    finished: progress?.finished === true && view === "on",
  }

  if (!owner && link.state !== "ok")
    return (
      <DeadLink
        state={link.state}
        stage={<Stage scene="link" s={stage} />}
        onRetry={checkLink}
        onSignIn={() => {
          navigate("/", true)
          onSession()
        }}
      />
    )

  if (!owner && restoring && token)
    return (
      <Restore
        token={token}
        stage={<Stage scene="welcome" s={stage} />}
        end={<Stage scene="done" s={stage} />}
        onBack={() => setRestoring(false)}
        onDone={() => {
          navigate("/", true)
          onSession()
        }}
      />
    )

  const go = (to: StepId) => {
    setError(undefined)
    setShown(undefined)
    navigate(setupPath(to))
  }
  const run = (job: () => Promise<void>) => {
    if (running.current) return
    running.current = true
    setBusy(true)
    setError(undefined)
    job()
      .catch((e: unknown) => {
        if (needsReauth(e)) setAgain(() => () => run(job))
        else setError({ at: "foot", text: errorText(e) })
      })
      .finally(() => {
        running.current = false
        setBusy(false)
      })
  }
  const leave = async (of: StepId, answer?: Parameters<typeof setupStep>[1]["answer"]) => {
    const p = isServerStep(of) ? await setupStep({ step: of }, answer ? { answer } : {}) : await setupProgress()
    setLeft(p)
    live.reload()
    go(nextStep(of, p))
  }

  const services = data.data?.agreements.services ?? []
  const finish: Partial<Record<StepId, (answers: Draft) => Promise<void>>> = {
    async languages() {
      if (await speech.send()) await leave("languages")
    },
    async access(answers) {
      if (answers.accessTouched) {
        const changes = accessChanges(answers.profiles, lookOfDraft(answers))
        await write(
          data.data?.readingOff && !isListed(answers.profiles)
            ? changes.filter(([k]) => k !== "a11y.reading")
            : changes,
        )
      }
      await leave("access")
    },
    async services(answers) {
      try {
        await agreementsDecide({ choices: services.map((v) => choiceOf(v, answers.services[v.service])) })
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 409) throw e
        data.reload()
        throw new Error(t("agreements.error.changed"), { cause: e })
      }
      data.reload()
      if (phone?.off !== false || isStuck(view)) await startPhone()
      await leave("services")
    },
    async backups() {
      if (shown) {
        await backupsKeySaved({ id: shown.id })
        return leave("backups")
      }
      try {
        const plan = await backupsPlanGet()
        const preset = level ?? plan.preset
        if (preset !== plan.preset && preset !== "own")
          await backupsPlanPut({ preset, schedule: plan.schedule, places: [...plan.places] })
        const key = await backupsKeyGet()
        if (preset !== "off" && !key.saved && !key.broken) return setShown(await backupsKeyReveal())
      } catch (e) {
        throw told(e)
      }
      return leave("backups")
    },
    async agent(answers) {
      const { kind, provider } = answers.agent
      const answer = answerOfDraft(answers.agent)
      const connection = connectionOf(answers.agent)
      if (kind !== "none") await consent(data.data?.agreements, "apps")
      if (connection) {
        try {
          await agentConnectionCreate(connection)
        } catch (e) {
          if (needsReauth(e)) throw e
          setError({
            at: codeOf(e) === "model-needed" && provider === "compatible" ? "model" : "key",
            text: connectionProblem(e, provider),
          })
          return
        }
        setDraft({ ...answers, agent: { ...answers.agent, keys: {}, address: "", model: "" } })
      }
      const on = String(kind !== "none")
      await write(
        kind === "none"
          ? [["agent.enabled", on]]
          : [
              ["agent.consent", on],
              ["agent.enabled", on],
            ],
      )
      data.reload()
      await leave("agent", answer)
    },
    async allow(answers) {
      const done = isStepDone("allow", progress)
      if (answers.ask !== undefined && (answers.askTouched || !done)) {
        const saved = settingMap(await settingsList())
        await write(presetChanges((key) => saved.get(key)?.value ?? "", answers.ask ? "ask" : "alone"))
      }
      await write([
        ["network.mitm", String(answers.traffic)],
        ["apps.grantAll", String(answers.grants)],
      ])
      await leave("allow")
    },
    async stash() {
      await consent(data.data?.agreements, "stash")
      data.reload()
      await leave("stash")
    },
  }

  const openTopic = (next: Topic) => {
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setChain(undefined)
    setTopic(next)
  }
  const waiting = (answers: Draft): Topic[] => {
    if (step === "services") return unread(answers, services).map((v) => v.service)
    return step === "agent" && !rulesRead(answers) ? ["apps"] : []
  }
  const forward = (answers: Draft) => {
    const job = finish[step]
    opener.current = null
    if (job) run(() => job(answers))
  }

  const createAccount = () => {
    if (d.password.length < MIN_PASSWORD) {
      setError({ at: "field", text: t("auth.error.short") })
      document.querySelector<HTMLInputElement>("[autocomplete=new-password]")?.focus()
      return
    }
    run(async () => {
      try {
        await setup({ token, name: d.name.trim(), password: d.password })
      } catch (e) {
        const dead = linkProblem(e)
        if (dead === "used" || dead === "expired") return setLink({ state: dead })
        throw e
      }
      setName(d.name.trim())
      setDraft({ ...d, password: "" })
      navigate(setupPath("languages"), true)
      onSession()
      await settingsPut(
        { key: "server.timeZone" },
        { value: new Intl.DateTimeFormat().resolvedOptions().timeZone },
      ).catch(() => undefined)
      if (Object.keys(d.own).length > 0) await write(lookChanges(lookOfDraft(d))).catch(() => undefined)
      if (theme !== startTheme)
        await settingsPut(
          { key: "appearance.look" },
          { value: document.documentElement.getAttribute("data-look") ?? "system" },
        ).catch(() => undefined)
    })
  }
  const recheck = () =>
    run(async () => {
      const r = await setupCheck({ token, purpose: "setup" })
      setLink({ state: "ok", fit: r.server, step: "welcome" })
    })

  const next = () => {
    if (step === "welcome") return fit?.ok === false ? recheck() : setLink({ state: "ok", fit, step: "you" })
    if (step === "you") return createAccount()
    if (step === "power") {
      if (view !== "off" && !isStuck(view)) return run(() => leave("power"))
      return run(async () => {
        await startPhone()
        live.reload()
      })
    }
    if (step === "done") return navigate("/")
    if (step === "stash" && !d.stash) {
      setError({ at: "field", text: t("setup.stash.tick") })
      document.querySelector<HTMLInputElement>("[name=stash]")?.focus()
      return undefined
    }
    if (step === "services" && isStale(services)) return window.location.reload()
    const texts = waiting(d)
    if (texts.length === 0) return forward(d)
    opener.current = main.current
    setChain(texts.length > 1 ? t("agreements.changed.part", { at: 1, of: texts.length }) : "")
    return setTopic(texts[0])
  }

  const reply = (about: Topic, given: Reply) => {
    if (given === "close") return setTopic(undefined)
    const yes = given === "yes"
    let changed = d
    if (about === "apps")
      changed = yes ? { ...d, rulesFor: answerOfDraft(d.agent) } : { ...d, agent: { ...d.agent, kind: "none" } }
    if (about === "microg" || about === "store") {
      const version = services.find((v) => v.service === about)?.version
      changed = {
        ...d,
        services: { ...d.services, [about]: yes },
        read: yes ? { ...d.read, [about]: version } : d.read,
      }
    }
    set(changed)
    if (chain === undefined) return setTopic(undefined)
    const texts = waiting(changed)
    if (texts.length > 0) {
      setChain(t("agreements.changed.part", { at: 2, of: 2 }))
      return setTopic(texts[0])
    }
    setTopic(undefined)
    return forward(changed)
  }

  /** Choices under Display are sent one after the other, so that none is lost while another is on its way. */
  const keep = (job: () => Promise<unknown>) => {
    saving.current = saving.current.then(job).then(
      () => undefined,
      (e: unknown) => setError({ at: "foot", text: errorText(e) }),
    )
  }
  const setLook = (change: Partial<Look>) => {
    const own = { ...d.own, ...change }
    set({ own })
    if (owner) keep(() => write(lookChanges({ ...lookOfDraft(d), ...change })))
  }
  const setScheme = (wanted: Theme) => {
    if (wanted === shownTheme()) return
    const look = otherLook()
    syncLook(look)
    setTheme(wanted)
    if (owner) keep(() => settingsPut({ key: "appearance.look" }, { value: look }))
  }

  const ready = !owner || (draft !== undefined && data.data !== undefined && progress !== undefined)
  const finished = progress?.finished === true
  const stuck = step === "power" && (isStuck(view) || view === "off")
  const label = (): string => {
    switch (step) {
      case "welcome":
        return t(fit?.ok === false ? "setup.action.check" : "setup.action.start")
      case "you":
        return t("setup.action.create")
      case "services":
        return t(phone?.off === false ? "auth.action.continue" : "setup.action.turnOn")
      case "power":
        if (view === "off") return t("setup.action.turnOn")
        if (view === "host") return t("setup.action.check")
        if (isStuck(view)) return t("common.action.retry")
        return t(view === "on" ? "auth.action.continue" : "setup.action.whileStarts")
      case "done":
        return t("setup.action.home")
      case "backups":
        return t(shown ? "backups.key.show.saved" : "auth.action.continue")
      default:
        return t("auth.action.continue")
    }
  }

  const head = (): readonly [title: string, text: string] => {
    switch (step) {
      case "welcome":
        return fit?.ok === false
          ? [
              t("setup.welcome.missingTitle"),
              t(fit.android ? "setup.welcome.missingOther" : "setup.welcome.missingText"),
            ]
          : [t("setup.welcome.title"), t("setup.welcome.text")]
      case "power":
        return powerWords(view, phone)
      case "backups":
        return shown
          ? [t("setup.backups.keyTitle"), t("setup.backups.keyText")]
          : [t("setup.backups.title"), t("setup.backups.text")]
      case "done": {
        if (progress && !finished) return [t("setup.ready.openTitle"), t(staysOff(openSteps(progress)))]
        const missing = view === "off" || isStuck(view)
        const known = name.trim()
        return [
          known
            ? t(missing ? "setup.ready.almostName" : "setup.ready.titleName", { name: known })
            : t(missing ? "setup.ready.almost" : "setup.ready.title"),
          t(missing ? "setup.ready.missing" : view === "on" ? "setup.ready.on" : "setup.ready.starting"),
        ]
      }
      default:
        return [t(`setup.${step}.title`), t(`setup.${step}.text`)]
    }
  }
  const [title, text] = head()
  const connected = data.data?.connections ?? []
  const fieldError = error?.at === "field" ? error.text : undefined
  const back = BACK[step]

  const body = (): ReactNode => {
    switch (step) {
      case "welcome":
        return fit ? <Welcome fit={fit} /> : null
      case "you":
        return <You d={d} set={set} error={fieldError} />
      case "languages":
        return <LanguagesStep s={speech} />
      case "access":
        return <Access d={d} set={set} readingOff={data.data?.readingOff === true} />
      case "services":
        return (
          <Services
            d={d}
            set={set}
            open={openTopic}
            agreed={(service) => services.some((v) => v.service === service && hasRead(d, v))}
          />
        )
      case "power":
        return <Power view={view} phone={phone} />
      case "backups":
        return (
          <BackupsStep
            level={level}
            shown={shown}
            onLevel={(to) => {
              setError(undefined)
              setLevel(to)
            }}
          />
        )
      case "agent":
        return (
          <Agent
            d={d}
            set={set}
            open={openTopic}
            problem={error?.at === "key" || error?.at === "model" ? { field: error.at, text: error.text } : undefined}
            connected={(p) => connected.some((c) => c.kind === "model" && c.provider === p)}
          />
        )
      case "allow":
        return (
          <>
            <Allow d={d} set={set} open={openTopic} />
            <PopcanLine enabled={data.data?.newsOn !== false} open={openTopic} />
          </>
        )
      case "stash":
        return <StashStep d={d} set={set} open={openTopic} error={fieldError} />
      default:
        return progress ? (
          <Ready
            progress={progress}
            stuckView={view === "off" || isStuck(view) ? view : undefined}
            store={services.some((v) => v.service === "store" && v.on && v.acceptedAt !== undefined)}
            connections={connected}
            passkeys={session.passkeys}
            go={go}
          />
        ) : null
    }
  }

  const topicService = topic === "microg" || topic === "store" ? services.find((v) => v.service === topic) : undefined
  const receiver =
    d.agent.kind === "app"
      ? t("setup.agent.appMaker")
      : d.agent.provider === "compatible"
        ? t("setup.agent.ownReceiver")
        : providerName(d.agent.provider)
  const canLater = CAN_WAIT.has(step)
  const later = () => (shown ? run(() => leave("backups")) : go("done"))
  const laterWord = t(shown ? "backups.key.show.later" : "setup.action.later")

  return (
    <>
      <SplitFrame
        {...kitProps.splitFrame}
        step={shown ? "key" : step}
        title={
          <>
            <span className="sr-only">{t("setup.position", { at: STEPS.indexOf(step) + 1, of: STEPS.length })} </span>
            {title}
          </>
        }
        description={text || undefined}
        brand={<PopcanLogo size={24} decorative />}
        onBack={shown ? () => setShown(undefined) : back ? () => go(back) : undefined}
        progress={<Progress step={step} progress={progress} />}
        end={
          <>
            {canLater ? (
              <Button variant="ghost" className="min-h-11 px-3 text-base lg:hidden" onClick={later}>
                {laterWord}
              </Button>
            ) : null}
            <Display look={lookOfDraft(d)} theme={theme} onLook={setLook} onTheme={setScheme} />
          </>
        }
        stage={<Stage scene={step} s={stage} badge={owner && ["backups", "agent", "allow", "stash"].includes(step)} />}
        footer={
          <>
            <p role="alert" className="basis-full text-base text-danger empty:hidden [overflow-wrap:anywhere]">
              {error?.at === "foot" ? error.text : null}
            </p>
            <Button
              ref={main}
              variant="neutral"
              loading={busy}
              disabled={!ready}
              className={MAIN}
              {...(TYPED.has(step) ? { type: "submit", form: "setup-form" } : { onClick: next })}
            >
              {label()}
            </Button>
            {step === "welcome" && fit?.ok === false ? (
              <Button variant="ghost" className={SIDE} onClick={() => setLink({ state: "ok", fit, step: "you" })}>
                {t("setup.action.without")}
              </Button>
            ) : null}
            {step === "welcome" ? (
              <Button variant="ghost" className={SIDE} onClick={() => setRestoring(true)}>
                {t("setup.action.haveBackup")}
              </Button>
            ) : null}
            {stuck ? (
              <Button variant="ghost" className={SIDE} disabled={busy} onClick={() => run(() => leave("power"))}>
                {t("setup.action.without")}
              </Button>
            ) : null}
            {step === "done" && progress && !finished ? (
              <Button variant="ghost" className={SIDE} onClick={() => go(openSteps(progress)[0] ?? "done")}>
                {t("setup.action.resume")}
              </Button>
            ) : null}
            {step === "languages" ? (
              <Button variant="ghost" className={SIDE} disabled={busy} onClick={() => run(() => leave("languages"))}>
                {t("setup.languages.notNow")}
              </Button>
            ) : null}
            {canLater ? (
              <Button variant="quiet" className={cn(wide, "-me-4 ms-auto px-4 max-lg:hidden")} onClick={later}>
                {laterWord}
              </Button>
            ) : null}
          </>
        }
      >
        {!ready ? (
          <p role="status" className="text-base text-muted-foreground">
            {data.error ? errorText(data.error) : t("app.loading")}
          </p>
        ) : TYPED.has(step) ? (
          <form
            id="setup-form"
            noValidate
            className="grid min-w-0 gap-7 max-lg:gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              next()
            }}
          >
            {body()}
          </form>
        ) : (
          body()
        )}
        {!ready && data.error ? (
          <Button className="justify-self-start" onClick={data.reload}>
            {t("common.action.retry")}
          </Button>
        ) : null}
      </SplitFrame>
      <p role="status" className="sr-only">
        {owner && view === "on" ? t("setup.badge.on") : ""}
      </p>
      <LanguagesTerms
        s={speech}
        onAccept={(ids) =>
          run(async () => {
            await speech.accept(ids)
            await leave("languages")
          })
        }
        onRefuse={() => run(() => speech.refuse())}
      />
      <TopicDialog
        topic={topic}
        part={chain}
        version={topicService?.version}
        agreed={topicService ? hasRead(d, topicService) : topic === "apps" ? rulesRead(d) : false}
        ask={d.ask}
        receiver={receiver}
        onReply={reply}
        onClosed={() => {
          if (opener.current?.isConnected) opener.current.focus()
          else document.querySelector<HTMLElement>("main h1")?.focus()
        }}
      />
      <Reauth
        open={again !== undefined}
        onOpenChange={(open) => !open && setAgain(undefined)}
        onDone={() => again?.()}
      />
    </>
  )
}

const openModels = () => navigate(settingsPath("agents/models"))

const phoneText = {
  off: "setup.todo.phoneOff",
  failed: "setup.todo.phoneDownload",
  space: "setup.todo.phoneSpace",
  host: "setup.todo.phoneHost",
} as const

function Ready({
  progress,
  stuckView,
  store,
  connections,
  passkeys,
  go,
}: {
  progress: SetupProgress
  stuckView: ReturnType<typeof phoneView> | undefined
  store: boolean
  connections: readonly ModelConnection[]
  passkeys: number
  go: (step: StepId) => void
}) {
  const more = useQuery("setup:ready", async () => {
    const [backups, mail, numbers] = await Promise.all([
      backupsOwnStatus().catch(() => undefined),
      mailAccountsList().catch(() => undefined),
      numbersOverview().catch(() => undefined),
    ])
    return {
      key: backups !== undefined && keyUnsaved(backups),
      mail: mail !== undefined && mail.items.length > 0,
      numbers: numbers !== undefined && numbers.lines.length > 0,
    }
  })
  const power: Todo[] = stuckView
    ? [
        {
          title: t("setup.todo.phone"),
          text: t(stuckView in phoneText ? phoneText[stuckView as keyof typeof phoneText] : "setup.todo.phoneFault"),
          to: () => go("power"),
        },
      ]
    : []
  const open = openSteps(progress)
  if (open.length > 0)
    return (
      <>
        {open.includes("services") ? null : <TodoList label={t("setup.ready.first")} items={power} />}
        <TodoList
          label={t("setup.ready.steps", { count: open.length })}
          items={open.map((id) => ({ title: stepName(id), text: t(`setup.todo.${id}`), to: () => go(id) }))}
        />
      </>
    )
  const first = [...power]
  if (more.data?.key)
    first.push({ title: t("setup.todo.key"), text: t("setup.todo.keyText"), to: () => navigate("/backups") })
  const answer = answerOf(progress)
  if (!progress.agentReady) {
    if (answer === "app") first.push({ title: t("setup.todo.app"), text: t("setup.todo.appText"), to: openModels })
    else if (connections.some((c) => c.kind === "model" && c.provider === answer))
      first.push(
        answer === "compatible"
          ? { title: t("setup.todo.serverCheck"), text: t("setup.todo.serverCheckText"), to: openModels }
          : { title: t("setup.todo.apiCheck"), text: t("setup.todo.apiCheckText"), to: openModels },
      )
    else if (answer === "compatible")
      first.push({ title: t("setup.todo.server"), text: t("setup.todo.serverText"), to: () => go("agent") })
    else if (answer !== "none")
      first.push({ title: t("setup.todo.api"), text: t("setup.todo.apiText"), to: () => go("agent") })
  }
  if (store)
    first.push({
      title: t("setup.todo.store"),
      text: t("setup.todo.storeText"),
      to: () => navigate("/phone/services"),
    })
  const secure = window.location.protocol === "https:"
  const later: Todo[] = []
  if (!secure)
    later.push({
      title: t("setup.todo.address"),
      text: t("setup.todo.addressText"),
      to: () => navigate(settingsPath("address")),
    })
  if (passkeys === 0)
    later.push({
      title: t("setup.todo.passkey"),
      text: t(secure ? "setup.todo.passkeyText" : "setup.todo.passkeyWait"),
      to: () => navigate(settingsPath("account")),
    })
  if (!more.data?.mail)
    later.push({ title: t("setup.todo.mail"), text: t("setup.todo.mailText"), to: () => navigate("/mail") })
  if (!more.data?.numbers)
    later.push({
      title: t("setup.todo.number"),
      text: t("setup.todo.numberText"),
      to: () => navigate("/calls/numbers"),
    })
  return (
    <>
      <TodoList label={t("setup.ready.first")} items={first} />
      <PopcanId />
      <TodoList label={t("setup.ready.when")} items={later} />
    </>
  )
}
