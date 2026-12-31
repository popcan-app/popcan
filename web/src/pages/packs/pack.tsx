import { Empty, LoadError, RadioGroup, RadioGroupItem, type MoreMenuItem } from "@popcan/ui"
import { useRef, useState, type ReactNode } from "react"
import {
  packsAdd,
  packsAnyway,
  packsBack,
  packsChoose,
  packsGet,
  packsJoin,
  packsKeep,
  packsRemove,
  packsShare,
  packsStep,
  packsUpdate,
  serverAppsList,
  serverAppsStop,
  type PackView,
} from "../../api/api.gen"
import { packIcon } from "../../api/pack-files"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { ViewSettingsDialog } from "../../lib/view-settings-dialog"
import { PageShell } from "../../shell/page-shell"
import { chatPath } from "../addresses"
import { appPath } from "../apps-model"
import { Column, Notice } from "../server-apps/bits"
import { Head } from "../server-apps/facts"
import { serverAppPath } from "../server-apps/paths"
import { Act, Ask, Dlg, DlgActions, Group, OpenRow } from "../settings/quiet"
import { skillPath } from "../skills-model"
import { About } from "./about"
import { Notes, WhatItCan } from "./card"
import { Decide } from "./changes"
import { PackFiles } from "./files"
import {
  authorNames,
  conflictsOf,
  fileName,
  fitsText,
  fitsTitle,
  isGoing,
  isSettled,
  ofServer,
  skillsOf,
  tried,
  undecided,
  type Choices,
} from "./model"
import { afterNotice } from "./notice"
import { Goes, Mark } from "./parts"
import { PACKS_PATH, sharePath } from "./paths"
import { answersOf, SettingsForm, type Drafts } from "./setup-form"
import { Steps } from "./steps"

const FAST = 2_000
const SLOW = 30_000

type Asking = "own" | "back" | "keep" | "remove" | "settings"

interface Card {
  /** The card the answers were given to */
  of: string
  choices: Choices
  view: PackView
}

const nowhere = () => Promise.resolve(false)

/** Whether the app itself stands on the server already, not only a skill beside it. */
const useServerHas = (v: PackView): boolean => {
  const asks = v.ownSkill === true && ofServer(v)
  const id = v.header.id
  return (
    useQuery(`pack-server-has:${asks}:${id}`, () =>
      asks ? serverAppsList().then((apps) => apps.some((a) => a.id === id)) : nowhere(),
    ).data ?? false
  )
}

function Fits({ v }: { v: PackView }) {
  if (!v.fits || v.state === "stopped") return null
  const app = v.header.app?.package
  return (
    <Notice
      title={fitsTitle(v.fits, v.header)}
      end={v.fits === "app" && app && <Goes to={appPath(app, "app")}>{t("packs.fits.appOpen")}</Goes>}
    >
      <p>{fitsText(v)}</p>
      {v.problems && v.problems.length > 0 && (
        <ul className="mt-2 grid list-disc gap-1 ps-4">
          {v.problems.map((p) => (
            <li key={`${p.file}:${p.line ?? 0}:${p.code}`} className="[overflow-wrap:anywhere]">
              <bdi>{p.line ? t("packs.problem.at", { file: p.file, line: p.line }) : p.file}</bdi>
              {": "}
              <bdi>{p.text}</bdi>
            </li>
          ))}
        </ul>
      )}
    </Notice>
  )
}

function Withdrawn({
  v,
  busy,
  onAnyway,
  onStop,
}: {
  v: PackView
  busy: string | undefined
  onAnyway: () => void
  onStop: () => void
}) {
  const { withdrawn: w } = v
  if (!w || v.installed === undefined) return null
  const paused = v.state === "stopped"
  return (
    <Notice
      title={paused ? t("packs.withdrawn.title", { why: w.why }) : t("packs.withdrawn.runs", { why: w.why })}
      end={
        paused && (
          <>
            <Act loading={busy === "anyway"} onClick={onAnyway}>
              {t("packs.withdrawn.anyway")}
            </Act>
            {ofServer(v) && (
              <Act loading={busy === "stop"} onClick={onStop}>
                {t("packs.withdrawn.stop")}
              </Act>
            )}
          </>
        )
      }
    >
      {paused && (
        <>
          <p>{t(ofServer(v) ? "packs.withdrawn.server" : "packs.withdrawn.code")}</p>
          {v.waiting !== undefined && <p>{t("packs.withdrawn.newer")}</p>}
          <p>{t("packs.withdrawn.anywayText")}</p>
        </>
      )}
    </Notice>
  )
}

function Failing({ v }: { v: PackView }) {
  const why = v.failing ?? []
  if (why.length === 0) return null
  const own = (v.changes ?? []).some((c) => c.mine)
  return (
    <Notice title={t(own ? "packs.failing.title" : "packs.failing.new")}>
      <p>{t("packs.failing.text")}</p>
      <ul className="grid list-disc gap-1 ps-4">
        {why.map((line) => (
          <li key={line} dir="auto" className="[overflow-wrap:anywhere]">
            {line}
          </li>
        ))}
      </ul>
    </Notice>
  )
}

/** The way to what a pack brought, once it is here. */
function Here({ v, onSettings }: { v: PackView; onSettings: () => void }) {
  const home = v.header.setup?.home ?? []
  const skills = skillsOf(v.can)
  const settings = v.waiting === undefined && (v.settings ?? []).length > 0
  return (
    <Group>
      {ofServer(v) && <OpenRow label={t("packs.steps.toServer")} href={serverAppPath(v.header.id)} />}
      {skills.map((slug) => (
        <OpenRow
          key={slug}
          label={t("packs.done.skills")}
          hint={skills.length > 1 ? <bdi>{slug}</bdi> : undefined}
          href={skillPath(slug)}
        />
      ))}
      {home.length > 0 && (
        <OpenRow label={t("packs.done.homeOpen")} hint={t("packs.done.home", { names: home.join(", ") })} href="/" />
      )}
      {settings && (
        <OpenRow label={t("packs.settings.installed")} hint={t("packs.settings.installedHint")} onOpen={onSettings} />
      )}
    </Group>
  )
}

function TakeAway({
  v,
  busy,
  onClose,
  onRemove,
}: {
  v: PackView
  busy: boolean
  onClose: () => void
  onRemove: (data: boolean) => void
}) {
  const [data, setData] = useState(false)
  const mine = (v.changes ?? []).filter((c) => c.mine)
  return (
    <Dlg
      onClose={onClose}
      title={t("packs.remove.title", { name: v.header.name })}
      description={t("packs.remove.text")}
      footer={
        <DlgActions danger onCancel={onClose} label={t("packs.remove.do")} busy={busy} onDo={() => onRemove(data)} />
      }
    >
      {mine.length > 0 && (
        <p className="font-medium [overflow-wrap:anywhere]">
          {t("packs.remove.changed", { count: mine.length, names: mine.map((c) => fileName(c.path)).join(", ") })}
        </p>
      )}
      <RadioGroup
        variant="row"
        aria-label={t("packs.remove.choice")}
        value={data ? "delete" : "keep"}
        onValueChange={(next) => setData(next === "delete")}
      >
        <RadioGroupItem value="keep" label={t("packs.remove.keepData")} description={t("packs.remove.keepDataHint")} />
        <RadioGroupItem value="delete" label={t("packs.remove.data")} description={t("packs.remove.dataHint")} />
      </RadioGroup>
    </Dlg>
  )
}

function Body({
  v,
  choices,
  busy,
  run,
  onChoose,
  asking,
  ask,
}: {
  v: PackView
  choices: Choices
  busy: string | undefined
  run: (id: string, work: () => Promise<unknown>) => void
  onChoose: (choices: Choices) => void
  asking: Asking | undefined
  ask: (what: Asking | undefined) => void
}) {
  const [drafts, setDrafts] = useState<Drafts>({})
  const [missed, setMissed] = useState(false)
  const close = () => ask(undefined)
  const serverHas = useServerHas(v)
  const at = { source: v.source, pack: v.header.id }
  const free = v.state === "free"
  const settled = isSettled(v)
  const going = (v.steps ?? []).length > 0 && !settled
  const update = v.waiting !== undefined && settled
  const offered = (free || update) && !v.fits
  const fields = offered ? (v.settings ?? []) : []
  const { values, bad, missing } = answersOf(fields, drafts)
  const open = undecided(v)
  const stuck = (v.failing ?? []).length > 0
  const yes = () => ({
    digest: v.digest,
    cardHash: v.cardHash,
    ...(Object.keys(values).length > 0 && { settings: values }),
    ...(Object.keys(choices).length > 0 && { choices }),
  })
  const ready = () => {
    const ok = !missing && bad.length === 0
    setMissed(!ok)
    return ok
  }
  const add = (replace: boolean) =>
    run("add", () => afterNotice(() => packsAdd(at, { ...yes(), ...(replace && { replace }) })))
  const agent = () =>
    run("agent", async () => {
      const { chat } = await packsJoin(at)
      navigate(chatPath(chat))
    })
  const press = (() => {
    const big = { size: "lg", variant: "neutral" } as const
    if (free && offered && !serverHas)
      return v.ownSkill ? (
        <Act {...big} loading={busy === "add"} disabled={stuck} onClick={() => ready() && ask("own")}>
          {t("packs.addAnyway")}
        </Act>
      ) : (
        <Act {...big} loading={busy === "add"} disabled={stuck} onClick={() => ready() && add(false)}>
          {t("packs.add")}
        </Act>
      )
    if (update && offered)
      return (
        <Act
          {...big}
          loading={busy === "update"}
          disabled={open > 0 || stuck}
          onClick={() => ready() && run("update", () => afterNotice(() => packsUpdate(at, yes())))}
        >
          {t("packs.update")}
        </Act>
      )
    return null
  })()
  const state = v.installed !== undefined && !update ? t("packs.state.added") : undefined
  return (
    <>
      <Head
        app={{ title: v.header.name, iconPath: packIcon(v.source, v.header.id) }}
        text={v.header.text}
        chip={
          <span className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 text-sm text-muted-foreground">
            <Mark of={v} />
            {v.header.authors.length > 0 && <bdi>{t("packs.mark.by", { names: authorNames(v.header.authors) })}</bdi>}
            <span>{t("packs.mark.version", { version: v.header.version })}</span>
            {state && !going && v.state === "added" && <span>{state}</span>}
          </span>
        }
      >
        {press}
      </Head>
      {missed && (missing || bad.length > 0) && (
        <p role="alert" className="text-sm text-danger">
          {t(missing ? "packs.settings.missing" : "packs.settings.badNumber")}
        </p>
      )}
      {update && open > 0 && <p className="text-sm text-muted-foreground">{t("packs.changes.decide")}</p>}
      <Withdrawn
        v={v}
        busy={busy}
        onAnyway={() => run("anyway", () => packsAnyway(at))}
        onStop={() => run("stop", () => serverAppsStop({ app: v.header.id }))}
      />
      {!going && <Fits v={v} />}
      {v.gone && v.installed !== undefined && (
        <Notice title={t("packs.gone.title")}>{t("packs.gone.text", { source: v.sourceName })}</Notice>
      )}
      {free && offered && v.ownSkill && (
        <Notice title={t("packs.own.title")}>{t(serverHas ? "packs.own.server" : "packs.own.text")}</Notice>
      )}
      <Steps v={v} busy={busy === "step"} onStep={(step) => run("step", () => packsStep(at, step))} onAgent={agent} />
      {going && !isGoing(v) && (
        <div>
          {v.installed === undefined ? (
            <Act disabled={busy !== undefined} onClick={() => ask("remove")}>
              {t("packs.leave")}
            </Act>
          ) : (
            <Act loading={busy === "back"} onClick={() => run("back", () => packsBack(at))}>
              {t("packs.steps.stay", { version: v.installed })}
            </Act>
          )}
        </div>
      )}
      {settled && <Here v={v} onSettings={() => ask("settings")} />}
      {update && v.header.news && (
        <section aria-label={t("packs.news.title")} className="grid gap-1">
          <h2 className="text-title font-medium">{t("packs.news.title")}</h2>
          <p dir="auto" className="max-w-[62ch]">
            {v.header.news}
          </p>
        </section>
      )}
      <Failing v={v} />
      <Decide v={v} busy={busy !== undefined} onChoose={onChoose} onJoin={agent} />
      <SettingsForm fields={fields} drafts={drafts} onDrafts={setDrafts} />
      {v.fits !== "refused" && <WhatItCan can={v.can} wishes={v.wishes} update={update} />}
      <Notes v={v} />
      <About v={v} />
      <PackFiles v={v} />
      <Ask
        open={asking === "own"}
        onClose={close}
        title={t("packs.own.title")}
        description={t("packs.own.text")}
        confirm={t("packs.addAnyway")}
        onConfirm={() => add(true)}
      />
      <Ask
        open={asking === "back"}
        onClose={close}
        title={t("packs.back.title", { version: v.back ?? 0 })}
        description={
          <>
            {t("packs.back.text")}
            {v.backLoses && v.backLoses.length > 0 && (
              <span className="mt-2 block font-medium text-foreground [overflow-wrap:anywhere]">
                {t("packs.back.loses", { count: v.backLoses.length, names: v.backLoses.map(fileName).join(", ") })}
              </span>
            )}
          </>
        }
        confirm={t("packs.back.do")}
        onConfirm={() => run("back", () => packsBack(at))}
      />
      <Ask
        open={asking === "keep"}
        onClose={close}
        title={t("packs.keep.title", { name: v.header.name })}
        description={t("packs.keep.text", { source: v.sourceName })}
        confirm={t("packs.keep.do")}
        onConfirm={() => run("keep", () => packsKeep(at).then(() => navigate(PACKS_PATH)))}
      />
      {asking === "remove" && (
        <TakeAway
          v={v}
          busy={busy === "remove"}
          onClose={close}
          onRemove={(data) =>
            run("remove", () => packsRemove({ ...at, ...(data && { data }) }).then(() => navigate(PACKS_PATH)))
          }
        />
      )}
      <ViewSettingsDialog
        skill={asking === "settings" ? (skillsOf(v.can)[0] ?? v.header.id) : undefined}
        name={v.header.name}
        onClose={close}
        onSaved={close}
      />
    </>
  )
}

/** One pack: its card before the yes, its steps, and what can be done with it later. */
export function PackPage({ source, pack }: { source: string; pack: string }) {
  const at = { source, pack }
  const [fast, setFast] = useState(false)
  const q = useQuery(`pack:${source}:${pack}`, () => packsGet(at), fast ? FAST : SLOW)
  const [card, setCard] = useState<Card>()
  const [asking, ask] = useState<Asking>()
  const [busy, setBusy] = useState<string>()
  const running = useRef(false)
  const going = q.data !== undefined && isGoing(q.data)
  if (fast !== going) setFast(going)
  const mine = card && q.data && card.of === q.data.cardHash ? card : undefined
  const v = mine?.view ?? q.data
  const missing = q.error instanceof ApiError && q.error.status === 404

  const run = (id: string, work: () => Promise<unknown>) => {
    if (running.current) return
    running.current = true
    setBusy(id)
    void tried(work).then(() => {
      running.current = false
      setBusy(undefined)
      ask(undefined)
      q.reload()
    })
  }
  const choose = (next: Choices) => {
    if (!q.data) return
    const of = q.data.cardHash
    const choices = { ...mine?.choices, ...next }
    run("choose", async () => {
      try {
        setCard({ of, choices, view: await packsChoose(at, { choices }) })
      } catch (e) {
        if (codeOf(e) === "changed" && Object.values(choices).includes("joined"))
          throw new Error(t("packs.error.notJoined"), { cause: e })
        throw e
      }
    })
  }
  const menu: MoreMenuItem[] =
    v && isSettled(v)
      ? [
          ...(v.back !== undefined ? [{ id: "back", label: t("packs.back.do"), onSelect: () => ask("back") }] : []),
          { id: "keep", label: t("packs.keep.do"), onSelect: () => ask("keep") },
          ...((v.changes ?? []).some((c) => c.mine) && conflictsOf(v).length === 0
            ? [
                {
                  id: "share",
                  label: t("packs.share.mend"),
                  onSelect: () => run("share", () => packsShare({ slug: pack }).then((s) => navigate(sharePath(s.id)))),
                },
              ]
            : []),
          { id: "remove", label: t("packs.remove.do"), onSelect: () => ask("remove") },
        ]
      : v && v.state !== "free"
        ? [{ id: "remove", label: t("packs.remove.do"), onSelect: () => ask("remove") }]
        : []
  let body: ReactNode
  if (missing)
    body = <Empty title={t("packs.error.notFound")} action={<Goes to={PACKS_PATH}>{t("packs.list.all")}</Goes>} />
  else if (!q.data && q.error) body = <LoadError {...kitProps.loadError} onRetry={q.reload} />
  else
    body = (
      <Loaded q={q}>
        {(data) => (
          <Body
            v={v ?? data}
            choices={mine?.choices ?? {}}
            busy={busy}
            run={run}
            onChoose={choose}
            asking={asking}
            ask={ask}
          />
        )}
      </Loaded>
    )
  return (
    <PageShell
      section="apps"
      pageKey={`pack:${source}:${pack}`}
      title={v?.header.name ?? t("packs.title")}
      unnamed={!v && !missing}
      onBack={() => navigate(PACKS_PATH)}
      backLabel={t("common.action.back")}
      menu={menu}
    >
      <Column width="page">{body}</Column>
    </PageShell>
  )
}
