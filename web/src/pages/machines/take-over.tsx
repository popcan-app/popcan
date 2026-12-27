import { Callout, Checkbox, LoadError, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  backupsPlacesAccept,
  mainTaking,
  mainTakingAnswer,
  mainTakingApp,
  mainTakingLeave,
  mainTakingStart,
  type MachineMainFinding,
  type MachineMainFound,
  type MachineMainFoundApp,
  type MachineMainStore,
  type MachineMainTaking,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { type MessageKey, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery, type Query } from "../../lib/use-query"
import { Command } from "../backups/bits"
import { TROUBLE } from "../backups/words"
import { wishText } from "../server-apps/model"
import type { BodyProps } from "../settings/body"
import { Act, Ask, Group, OpenRow, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Headline, Mark } from "./bits"
import { findingName, openFindings } from "./main-model"
import { listed, said } from "./model"
import { lostPath, SERVERS, TAKE_OVER } from "./paths"

const LOOK_MS = 5_000
const SLOW_MS = 30_000

const TROUBLES: Readonly<Partial<Record<string, MessageKey>>> = TROUBLE

const COPY = {
  looks: "machines.take.copy.looks",
  waits: "machines.take.copy.waits",
  none: "machines.take.copy.none",
} as const

const MARKS = { away: "warn", here: "ok", taken: "ok", refuses: "error" } as const

export const useTaking = (on = true, every = SLOW_MS): Query<MachineMainTaking | undefined> =>
  useQuery(`main-taking:${on}`, () => (on ? mainTaking() : Promise.resolve(undefined)), on ? every : 0)

/** Said over the list of the servers while the owner has not finished it. */
export function TakingNotice() {
  const taking = useTaking().data
  if (!taking) return null
  const open = openFindings(taking).some((f) => !f.answer)
  if (taking.state !== "asks" && taking.state !== "takes" && !(taking.state === "taken" && open)) return null
  return (
    <Callout
      tone="warn"
      role="status"
      title={t(
        taking.state === "asks"
          ? "machines.take.ask.title"
          : taking.state === "takes"
            ? "machines.take.takes.title"
            : "machines.take.things.title",
      )}
      actions={<Act onClick={() => navigate(TAKE_OVER)}>{t("machines.phone.logins.stopped.look")}</Act>}
    />
  )
}

function Found({ m, asks }: { m: MachineMainFound; asks: boolean }) {
  const mark = <Mark status={MARKS[m.state]}>{t(`machines.take.state.${m.state}`)}</Mark>
  const label = <bdi>{m.name}</bdi>
  const hint =
    m.state === "refuses" && m.code
      ? t(`machines.take.refuses.${m.code}`)
      : m.state === "away"
        ? t("machines.take.away")
        : undefined
  if (!asks && m.state === "away")
    return (
      <OpenRow
        label={label}
        hint={`${t("machines.take.away")}. ${t("machines.one.remove.away")}`}
        value={mark}
        href={lostPath(m.machine)}
      />
    )
  return (
    <Row label={label} hint={hint}>
      {mark}
    </Row>
  )
}

function May({ app }: { app: MachineMainFoundApp }) {
  return (
    <span className="grid gap-2">
      <span className="[overflow-wrap:anywhere]">{t("machines.take.may.from", { images: listed(app.images) })}</span>
      <span>{t(app.wishes.length > 0 ? "machines.take.may.text" : "machines.take.may.none")}</span>
      {app.wishes.map((w) => (
        <span key={`${w.code}:${w.service}:${w.subject}`} className="[overflow-wrap:anywhere]">
          {wishText(w)}
        </span>
      ))}
    </span>
  )
}

function Finding({
  f,
  place,
  can,
  reload,
}: {
  f: MachineMainFinding
  place: string | undefined
  can: boolean
  reload: () => void
}) {
  const [busy, setBusy] = useState<boolean>()
  const [app, setApp] = useState<MachineMainFoundApp>()
  const [noStore, setNoStore] = useState(false)
  const fate = f.fate as Exclude<MachineMainFinding["fate"], "known">
  const name = findingName(f)
  const words = { yes: t(`machines.take.yes.${fate}`), no: t(`machines.take.no.${fate}`) }
  const answer = (take: boolean) => {
    setBusy(take)
    setNoStore(false)
    void attempt(() =>
      said(() =>
        mainTakingAnswer({ machine: f.machine, kind: f.kind, id: f.id, take }).catch((e: unknown) => {
          setNoStore(codeOf(e) === "store")
          throw e
        }),
      ).finally(reload),
    ).then(() => setBusy(undefined))
  }
  const look = () => {
    setBusy(true)
    void attempt(() => said(() => mainTakingApp({ machine: f.machine, app: f.id })).then(setApp)).then(() =>
      setBusy(undefined),
    )
  }
  const asks = f.kind === "app" && (fate === "unknown" || fate === "newer")
  const copy = f.copy && f.copy !== "has" && f.answer !== "leave" ? COPY[f.copy] : undefined
  const what = `${t(`machines.take.fate.${fate}`)}${copy ? ` · ${t(copy)}` : ""}`
  return (
    <Row
      label={<bdi>{name}</bdi>}
      hint={place ? t("machines.take.place", { name: place, what }) : what}
      value={f.answer ? words[f.answer === "take" ? "yes" : "no"] : undefined}
    >
      {!f.answer && can ? (
        <span className="flex flex-wrap items-center gap-2">
          {noStore && (
            <Act variant="quiet" onClick={() => navigate("/backups")}>
              {t("machines.take.store")}
            </Act>
          )}
          <Act
            aria-label={t("machines.take.answerFor", { answer: words.yes, name })}
            loading={busy === true}
            disabled={busy === false}
            onClick={() => (asks ? look() : answer(true))}
          >
            {words.yes}
          </Act>
          <Act
            variant="quiet"
            aria-label={t("machines.take.answerFor", { answer: words.no, name })}
            loading={busy === false}
            disabled={busy === true}
            onClick={() => answer(false)}
          >
            {words.no}
          </Act>
          <Ask
            open={app !== undefined}
            onClose={() => setApp(undefined)}
            title={t("machines.take.may.title", { name: app?.title || name })}
            description={app && <May app={app} />}
            confirm={words.yes}
            tone="primary"
            onConfirm={() => answer(true)}
          />
        </span>
      ) : undefined}
    </Row>
  )
}

function Store({ s, reload }: { s: MachineMainStore; reload: () => void }) {
  const [asked, setAsked] = useState(false)
  const [busy, setBusy] = useState(false)
  const locked = s.trouble === "locked"
  const words = t(locked ? "machines.take.stores.go" : "machines.take.stores.retry")
  const use = () => {
    setBusy(true)
    void attempt(() => said(() => backupsPlacesAccept({ id: s.id }, { off: locked })).finally(reload)).then(() =>
      setBusy(false),
    )
  }
  const why = locked
    ? t("machines.take.stores.locked")
    : t(s.trouble === "" ? "machines.take.stores.unused" : (TROUBLES[s.trouble] ?? TROUBLE.failed))
  return (
    <Row label={<bdi>{s.name}</bdi>} hint={s.looks ? t("machines.take.stores.looks") : why}>
      {s.looks ? undefined : (
        <>
          <Act
            aria-label={t("machines.take.answerFor", { answer: words, name: s.name })}
            loading={busy}
            onClick={() => (locked ? setAsked(true) : use())}
          >
            {words}
          </Act>
          <Ask
            open={asked}
            onClose={() => setAsked(false)}
            title={t("machines.take.stores.ask.title", { name: s.name })}
            description={t("machines.take.stores.ask.text")}
            confirm={words}
            tone="danger"
            onConfirm={use}
          />
        </>
      )}
    </Row>
  )
}

function Start({ others, reload }: { others: readonly string[]; reload: () => void }) {
  const [off, setOff] = useState(false)
  const [asked, setAsked] = useState<"without" | "again">()
  const [busy, setBusy] = useState(false)
  const run = (what: () => Promise<unknown>) => {
    setBusy(true)
    void attempt(() => said(what).finally(reload)).then(() => setBusy(false))
  }
  const take = (again: boolean) =>
    run(() =>
      mainTakingStart({ off, again }).catch((e: unknown) => {
        if (codeOf(e) !== "later" || again) throw e
        setAsked("again")
      }),
    )
  return (
    <section className="grid min-w-0 gap-4">
      <label className="flex min-h-11 min-w-0 items-start gap-3 py-1.5 text-sm">
        <Checkbox className="mt-0.5" checked={off} onCheckedChange={(v) => setOff(v === true)} />
        <span className="grid max-w-[62ch] min-w-0 gap-0.5">
          <span className="font-medium">{t("machines.take.off.label")}</span>
          <span className="text-muted-foreground">{t("machines.take.off.text")}</span>
        </span>
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <Act
          variant="neutral"
          disabled={!off}
          loading={busy}
          onClick={() => (others.length > 0 ? setAsked("again") : take(false))}
        >
          {t("machines.take.do")}
        </Act>
        <Act variant="quiet" disabled={busy} onClick={() => setAsked("without")}>
          {t("machines.take.without.do")}
        </Act>
      </div>
      <Ask
        open={asked === "again" && others.length > 0}
        onClose={() => setAsked(undefined)}
        title={t("machines.take.again.title")}
        description={t("machines.take.again.text", { names: listed(others) })}
        confirm={t("machines.take.again.confirm")}
        tone="danger"
        onConfirm={() => take(true)}
      />
      <Ask
        open={asked === "without"}
        onClose={() => setAsked(undefined)}
        title={t("machines.take.without.title")}
        description={t("machines.take.without.text")}
        confirm={t("machines.take.without.do")}
        tone="danger"
        onConfirm={() => run(() => mainTakingLeave())}
      />
    </section>
  )
}

export function TakeOver({ now }: BodyProps) {
  const q = useTaking(true, LOOK_MS)
  const taking = q.data
  if (!taking)
    return q.error ? (
      <LoadError {...kitProps.loadError} onRetry={q.reload} />
    ) : (
      <Skeleton className="h-40 w-full rounded-xl" />
    )
  const { state, machines, heard, command } = taking
  if (state === "none") return <Quiet>{t("machines.take.none")}</Quiet>
  const asks = state === "asks"
  const goes = state === "takes" || state === "taken"
  const missing = machines.filter((m) => m.state === "away").length
  const things = openFindings(taking)
  const same = taking.things.length - things.length
  return (
    <>
      <Headline
        status={state === "takes" ? "busy" : state === "taken" ? "ok" : undefined}
        title={t(`machines.take.${asks ? "ask" : state}.title`)}
        text={
          asks
            ? t(taking.backupAt > 0 ? "machines.take.ask.text" : "machines.take.ask.textOpen", {
                when: saidWhen(taking.backupAt, now),
              })
            : t(`machines.take.${state}.text`)
        }
      >
        {state === "taken" || state === "left" ? (
          <Act onClick={() => navigate(SERVERS)}>{t("machines.one.back")}</Act>
        ) : null}
      </Headline>
      {heard && (
        <Callout tone="neutral" role="status" title={t("machines.take.heard.title")}>
          {t("machines.take.heard.text")}
        </Callout>
      )}
      {machines.length > 0 && state !== "left" && (
        <Group title={t("machines.list.label")}>
          {machines.map((m) => (
            <Found key={m.machine} m={m} asks={asks} />
          ))}
        </Group>
      )}
      {missing > 0 && command !== "" && state !== "left" && (
        <Group
          title={t("machines.take.command.title", { count: missing })}
          description={t("machines.take.command.text")}
        >
          <div className="py-3">
            <Command text={command} label={t("machines.add.go.command")} />
          </div>
        </Group>
      )}
      {taking.stores.length > 0 && goes && (
        <Group title={t("machines.take.stores.title")} description={t("machines.take.stores.text")}>
          {taking.stores.map((s) => (
            <Store key={s.id} s={s} reload={q.reload} />
          ))}
        </Group>
      )}
      {things.length > 0 && state !== "left" && (
        <Group title={t("machines.take.things.title")} description={t("machines.take.things.text")}>
          {things.map((f) => (
            <Finding
              key={`${f.machine}:${f.kind}:${f.id}`}
              f={f}
              place={machines.find((m) => m.machine === f.machine)?.name}
              can={goes}
              reload={q.reload}
            />
          ))}
        </Group>
      )}
      {same > 0 && goes && <Quiet>{t("machines.take.same", { count: same })}</Quiet>}
      {asks && <Start others={machines.filter((m) => m.code === "term").map((m) => m.name)} reload={q.reload} />}
      {goes && !heard && <Quiet>{t("machines.take.unheard")}</Quiet>}
    </>
  )
}
