import { Callout, Checkbox, LoadError, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  backupsPlacesAccept,
  mainTaking,
  mainTakingAnswer,
  mainTakingApp,
  mainTakingBring,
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
import { whyText, wishText } from "../server-apps/model"
import type { BodyProps } from "../settings/body"
import { Act, Ask, Group, OpenRow, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Headline, Mark } from "./bits"
import { appsToBring, findingName, missingApps, openFindings, otherOne, takingWaits } from "./main-model"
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
  if (!taking || taking.state === "none") return null
  const { state } = taking
  const open = openFindings(taking).some((f) => !f.answer)
  const apps = missingApps(taking).some((f) => !f.answer)
  if (state !== "asks" && state !== "takes" && !open && !apps) return null
  return (
    <Callout
      tone="warn"
      role="status"
      title={t(
        state === "asks"
          ? "machines.take.ask.title"
          : takingWaits(taking)
            ? "machines.take.takes.none.title"
            : state === "takes"
              ? "machines.take.takes.title"
              : open
                ? "machines.take.things.title"
                : "machines.take.all.title",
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

function copyText(f: MachineMainFinding, now: number): string {
  if (f.copy === "has") return f.at > 0 ? t("machines.take.copy.has", { when: saidWhen(f.at, now) }) : ""
  return f.copy ? t(COPY[f.copy]) : ""
}

function Finding({
  f,
  other,
  names,
  now,
  can,
  reload,
}: {
  f: MachineMainFinding
  /** What the same app left behind on another server */
  other?: MachineMainFinding
  names: ReadonlyMap<string, string>
  now: number
  can: boolean
  reload: () => void
}) {
  const [busy, setBusy] = useState<"yes" | "no" | "other">()
  const [app, setApp] = useState<MachineMainFoundApp>()
  const [noStore, setNoStore] = useState(false)
  const [instead, setInstead] = useState(false)
  const fate = f.fate as Exclude<MachineMainFinding["fate"], "known" | "older">
  const name = findingName(f)
  const words = { yes: t(`machines.take.yes.${fate}`), no: t(`machines.take.no.${fate}`) }
  const place = names.get(f.machine)
  const answer = (which: "yes" | "no" | "other") => {
    setBusy(which)
    setNoStore(false)
    void attempt(() =>
      said(() =>
        mainTakingAnswer({
          machine: which === "other" && other ? other.machine : f.machine,
          kind: f.kind,
          id: f.id,
          take: which !== "no",
        }).catch((e: unknown) => {
          setNoStore(codeOf(e) === "store")
          throw e
        }),
      ).finally(reload),
    ).then(() => setBusy(undefined))
  }
  const look = () => {
    setBusy("yes")
    void attempt(() => said(() => mainTakingApp({ machine: f.machine, app: f.id })).then(setApp)).then(() =>
      setBusy(undefined),
    )
  }
  const asks = f.kind === "app" && (fate === "unknown" || fate === "newer")
  const elsewhere = other ? (names.get(other.machine) ?? "") : ""
  const useOther = t("machines.take.older.do", { name: elsewhere })
  const what = [
    t(`machines.take.fate.${fate}`),
    f.answer !== "leave" && f.copy && copyText(f, now),
    f.back === "failed" && whyText(f.code),
    f.back === "waits" && f.code === "side" && t("machines.take.back.side"),
    !f.answer && (f.code === "reads" || (f.code === "asks" && f.copy === "has")) && t(`machines.take.back.${f.code}`),
    other &&
      (other.at > 0
        ? t("machines.take.older.at", { name: elsewhere, when: saidWhen(other.at, now) })
        : t("machines.take.older.somewhen", { name: elsewhere })),
  ]
    .filter(Boolean)
    .join(" · ")
  const otherFirst = other !== undefined && other.at > f.at
  const useIt = (
    <Act
      key="yes"
      variant={otherFirst ? "quiet" : "ghost"}
      aria-label={t("machines.take.answerFor", { answer: words.yes, name })}
      loading={busy === "yes"}
      disabled={busy !== undefined && busy !== "yes"}
      onClick={() => (asks ? look() : answer("yes"))}
    >
      {words.yes}
    </Act>
  )
  const useThat = other && (
    <Act
      key="other"
      variant={otherFirst ? "ghost" : "quiet"}
      aria-label={t("machines.take.answerFor", { answer: useOther, name })}
      loading={busy === "other"}
      disabled={busy !== undefined && busy !== "other"}
      onClick={() => answer("other")}
    >
      {useOther}
    </Act>
  )
  return (
    <Row
      label={<bdi>{name}</bdi>}
      hint={place ? t("machines.take.place", { name: place, what }) : what}
      value={
        !f.answer
          ? undefined
          : f.answer === "take" && f.back
            ? t(`machines.take.back.${f.back}`)
            : words[f.answer === "take" ? "yes" : "no"]
      }
    >
      {!f.answer && can ? (
        <span className="flex flex-wrap items-center gap-2">
          {noStore && (
            <Act variant="quiet" onClick={() => navigate("/backups")}>
              {t("machines.take.store")}
            </Act>
          )}
          {otherFirst ? [useThat, useIt] : [useIt, useThat]}
          <Act
            variant="quiet"
            aria-label={t("machines.take.answerFor", { answer: words.no, name })}
            loading={busy === "no"}
            disabled={busy !== undefined && busy !== "no"}
            onClick={() => answer("no")}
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
            onConfirm={() => answer("yes")}
          />
        </span>
      ) : other && f.answer === "take" && can ? (
        <>
          <Act
            variant="quiet"
            aria-label={t("machines.take.answerFor", {
              answer: t("machines.take.instead.do", { name: elsewhere }),
              name,
            })}
            loading={busy === "other"}
            onClick={() => setInstead(true)}
          >
            {t("machines.take.instead.do", { name: elsewhere })}
          </Act>
          <Ask
            open={instead}
            onClose={() => setInstead(false)}
            title={t("machines.take.instead.title", { app: name, name: elsewhere })}
            description={t("machines.take.instead.text")}
            confirm={useOther}
            tone="danger"
            onConfirm={() => answer("other")}
          />
        </>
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

/** Goes on without the servers that are not here, after a question. */
function Without({ reload, disabled }: { reload: () => void; disabled?: boolean }) {
  const [asked, setAsked] = useState(false)
  const [busy, setBusy] = useState(false)
  const go = () => {
    setBusy(true)
    void attempt(() => said(() => mainTakingLeave()).finally(reload)).then(() => setBusy(false))
  }
  return (
    <>
      <Act variant="quiet" disabled={disabled} loading={busy} onClick={() => setAsked(true)}>
        {t("machines.take.without.do")}
      </Act>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("machines.take.without.title")}
        description={t("machines.take.without.text")}
        confirm={t("machines.take.without.do")}
        tone="danger"
        onConfirm={go}
      />
    </>
  )
}

function BringAll({ apps, reload }: { apps: readonly MachineMainFinding[]; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const works = apps.some((f) => f.back === "waits" || f.back === "comes")
  const bring = () => {
    setBusy(true)
    void attempt(() => said(() => mainTakingBring()).finally(reload)).then(() => setBusy(false))
  }
  return (
    <>
      {works && <Quiet>{t("machines.take.all.working")}</Quiet>}
      {!works && appsToBring(apps).length > 0 && (
        <div className="flex py-3">
          <Act variant="neutral" loading={busy} onClick={bring}>
            {t("machines.take.all.do")}
          </Act>
        </div>
      )}
    </>
  )
}

function Start({ others, reload }: { others: readonly string[]; reload: () => void }) {
  const [off, setOff] = useState(false)
  const [asked, setAsked] = useState(false)
  const [busy, setBusy] = useState(false)
  const run = (what: () => Promise<unknown>) => {
    setBusy(true)
    void attempt(() => said(what).finally(reload)).then(() => setBusy(false))
  }
  const take = (again: boolean) =>
    run(() =>
      mainTakingStart({ off, again }).catch((e: unknown) => {
        if (codeOf(e) !== "later" || again) throw e
        setAsked(true)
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
          onClick={() => (others.length > 0 ? setAsked(true) : take(false))}
        >
          {t("machines.take.do")}
        </Act>
        <Without reload={reload} disabled={busy} />
      </div>
      <Ask
        open={asked && others.length > 0}
        onClose={() => setAsked(false)}
        title={t("machines.take.again.title")}
        description={t("machines.take.again.text", { names: listed(others) })}
        confirm={t("machines.take.again.confirm")}
        tone="danger"
        onConfirm={() => take(true)}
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
  const works = !asks
  const waits = takingWaits(taking)
  const things = openFindings(taking)
  const apps = missingApps(taking)
  const same = taking.things.filter((f) => f.fate === "known").length
  const names = new Map(machines.map((m) => [m.machine, m.name]))
  return (
    <>
      <Headline
        status={state === "takes" ? "busy" : state === "taken" ? "ok" : undefined}
        title={t(waits ? "machines.take.takes.none.title" : `machines.take.${asks ? "ask" : state}.title`)}
        text={
          asks
            ? t(taking.backupAt > 0 ? "machines.take.ask.text" : "machines.take.ask.textOpen", {
                when: saidWhen(taking.backupAt, now),
              })
            : t(waits ? "machines.take.takes.none.text" : `machines.take.${state}.text`)
        }
      >
        {state === "taken" || state === "left" ? (
          <Act onClick={() => navigate(SERVERS)}>{t("machines.one.back")}</Act>
        ) : waits ? (
          <Without reload={q.reload} />
        ) : null}
      </Headline>
      {heard && (
        <Callout tone="neutral" role="status" title={t("machines.take.heard.title")}>
          {t("machines.take.heard.text")}
        </Callout>
      )}
      {works && !heard && taking.lost.length === 0 && (
        <Callout tone="warn" role="status" title={t("machines.take.lost.title")}>
          {t("machines.take.lost.text")}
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
      {taking.stores.length > 0 && works && (
        <Group title={t("machines.take.stores.title")} description={t("machines.take.stores.text")}>
          {taking.stores.map((s) => (
            <Store key={s.id} s={s} reload={q.reload} />
          ))}
        </Group>
      )}
      {apps.length > 0 && (
        <Group title={t("machines.take.all.title")} description={t("machines.take.all.text")}>
          {works && <BringAll apps={apps} reload={q.reload} />}
          {apps.map((f) => (
            <Finding
              key={`${f.machine}:${f.id}`}
              f={f}
              other={otherOne(taking, f)}
              names={names}
              now={now}
              can={works}
              reload={q.reload}
            />
          ))}
        </Group>
      )}
      {things.length > 0 && (
        <Group title={t("machines.take.things.title")} description={t("machines.take.things.text")}>
          {things.map((f) => (
            <Finding
              key={`${f.machine}:${f.kind}:${f.id}`}
              f={f}
              names={names}
              now={now}
              can={works}
              reload={q.reload}
            />
          ))}
        </Group>
      )}
      {same > 0 && goes && <Quiet>{t("machines.take.same", { count: same })}</Quiet>}
      {asks && <Start others={machines.filter((m) => m.code === "term").map((m) => m.name)} reload={q.reload} />}
      {works && !heard && taking.lost.length > 0 && <Quiet>{t("machines.take.unheard")}</Quiet>}
    </>
  )
}
