import { Callout, LoadError, RadioGroup, RadioGroupItem, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  mainMove,
  mainMoveBack,
  mainMoveClear,
  mainMoveStart,
  mainMoveStop,
  sessionState,
  type MachineMainBefore,
  type MachineMainChange,
  type MachineMainMove,
  type MachineMainMoveState,
  type MachineMainTarget,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { bytes, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery, type Query } from "../../lib/use-query"
import type { BodyProps } from "../settings/body"
import { settingsPath } from "../settings/map"
import { Act, Ask, Flip, Group, OpenRow, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Headline, useServers } from "./bits"
import {
  addressAfter,
  canStopMain,
  mainMoves,
  mainPhases,
  mainProblem,
  mainWhy,
  notMovedLately,
  staysBefore,
  thingKey,
  toDo,
  workText,
} from "./main-model"
import { hard, said } from "./model"
import { lasting } from "./move-model"
import { ADD_SERVER, MOVE_MAIN, SERVERS } from "./paths"
import { Phases } from "./progress"

const SLOW = 15_000
const FAST = 2_000

const STOPS = ["calls", "agents", "panel", "phone"] as const

const PAGES: Partial<Record<MachineMainChange["thing"], string>> = {
  passkeys: settingsPath("account"),
  clients: settingsPath("address/claude"),
  hooks: settingsPath("advanced/webhooks"),
  git: settingsPath("advanced/git"),
  backups: "/backups",
}

export function useMainMove(on = true): Query<MachineMainMoveState | undefined> {
  const [busy, setBusy] = useState(false)
  const q = useQuery(
    `main-move:${on}`,
    () => (on ? mainMove() : Promise.resolve(undefined)),
    on ? (busy ? FAST : SLOW) : 0,
  )
  const working = mainMoves(q.data?.job)
  if (busy !== working) setBusy(working)
  return q
}

/** Said over the list of the servers: a move that runs, or the copy it left. */
export function MainNotice({ nameOf }: { nameOf: (machine: string) => string }) {
  const { data } = useMainMove()
  if (!data) return null
  const { job, before } = data
  if (mainMoves(job))
    return (
      <Callout
        tone="neutral"
        role="status"
        title={t("machines.main.working", { name: nameOf(job.to) })}
        actions={<Act onClick={() => navigate(MOVE_MAIN)}>{t("machines.phone.move.look")}</Act>}
      >
        {workText(job.step)}
      </Callout>
    )
  if (before?.way !== "move" || !before.keeps) return null
  return (
    <Callout
      tone="neutral"
      title={t("machines.main.copy.title", { name: before.name })}
      actions={<Act onClick={() => navigate(MOVE_MAIN)}>{t("machines.phone.logins.stopped.look")}</Act>}
    />
  )
}

function Work({ job, name, reload }: { job: MachineMainMove; name: string; reload: () => void }) {
  const [asked, setAsked] = useState(false)
  return (
    <>
      <Headline status="busy" title={t("machines.main.working", { name })} text={workText(job.step)} />
      <Phases phases={mainPhases(name)} work={job}>
        {job.code !== "" && (
          <p className="max-w-[62ch] text-sm">
            {job.code === "away" ? t("machines.phone.move.waits") : mainWhy(job.code)}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
          <span role={job.stopping ? "status" : undefined}>
            {t(job.stopping ? "machines.phone.move.stopping" : "machines.phone.move.leave")}
          </span>
          {canStopMain(job) && <Act onClick={() => setAsked(true)}>{t("machines.phone.move.stop.do")}</Act>}
        </div>
      </Phases>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("machines.phone.move.stop.title")}
        description={t("machines.main.stop.text")}
        confirm={t("machines.phone.move.stop.do")}
        tone="primary"
        onConfirm={() => void attempt(() => said(() => mainMoveStop()).finally(reload))}
      />
    </>
  )
}

function Before({ before, now, reload }: { before: MachineMainBefore; now: number; reload: () => void }) {
  const [asked, setAsked] = useState<"back" | "clear">()
  const [busy, setBusy] = useState(false)
  const { name, keeps, back, clearAt } = before
  const label = t("machines.phone.back.label", { name })
  const run = (what: () => Promise<unknown>) => {
    setBusy(true)
    void attempt(() => said(what).finally(reload)).then(() => setBusy(false))
  }
  return (
    <>
      {keeps && (
        <Headline
          title={t("machines.main.copy.title", { name })}
          text={
            clearAt * 1000 > now
              ? t("machines.main.copy.until", { date: shortDate(clearAt) })
              : t(clearAt > 0 ? "machines.main.copy.saved" : "machines.main.copy.open")
          }
        >
          <Act variant="neutral" loading={busy} onClick={() => setAsked("clear")}>
            {t("machines.main.copy.do")}
          </Act>
        </Headline>
      )}
      {back && (
        <Group title={t("machines.phone.back.title")}>
          <Row label={label} hint={t("machines.main.back.hint")}>
            <Act aria-label={label} disabled={busy} onClick={() => setAsked("back")}>
              {t("machines.phone.back.do")}
            </Act>
          </Row>
        </Group>
      )}
      <Ask
        open={asked === "clear"}
        onClose={() => setAsked(undefined)}
        title={t("machines.main.copy.ask")}
        description={t("machines.main.copy.askText", { name })}
        confirm={t("machines.main.copy.confirm")}
        tone="danger"
        onConfirm={() => run(() => mainMoveClear())}
      />
      <Ask
        open={asked === "back"}
        onClose={() => setAsked(undefined)}
        title={t("machines.main.back.ask", { name })}
        description={t("machines.main.back.text")}
        confirm={t("machines.main.back.confirm")}
        tone="primary"
        onConfirm={() => run(() => mainMoveBack())}
      />
    </>
  )
}

function ToDo({
  title,
  things,
  point,
  links,
}: {
  title: string
  things: MachineMainChange["thing"][]
  point?: string
  links?: boolean
}) {
  if (things.length === 0 && !point) return null
  return (
    <Group title={title}>
      {point && (
        <Row
          label={t("machines.main.todo.point.label", { address: point })}
          hint={t("machines.main.todo.point.text")}
        />
      )}
      {things.map((thing) => {
        const key = links && thing === "passkeys" ? "newKeys" : thingKey(thing)
        const words = { label: t(`machines.main.todo.${key}.label`), hint: t(`machines.main.todo.${key}.text`) }
        const href = links || thing === "backups" ? PAGES[thing] : undefined
        return href ? <OpenRow key={thing} {...words} href={href} /> : <Row key={thing} {...words} />
      })}
    </Group>
  )
}

function Done({
  before,
  changes,
  name,
  now,
  reload,
}: {
  before: MachineMainBefore
  changes: readonly MachineMainChange[]
  name: string
  now: number
  reload: () => void
}) {
  const left = toDo(changes, false).filter((x) => x !== "address" && x !== "sign-ins" && x !== "backups")
  return (
    <>
      <Headline
        status={before.heard ? "ok" : "warn"}
        title={t("machines.main.done.title", { name })}
        text={
          before.heard
            ? t("machines.main.done.text", { when: saidWhen(before.since, now) })
            : t("machines.main.done.unheard", { name: before.name })
        }
      />
      <Before before={before} now={now} reload={reload} />
      <ToDo title={t("machines.main.todo.moved")} things={left} links />
      <Quiet>{t("machines.main.todo.snapshot")}</Quiet>
    </>
  )
}

function NoPassword() {
  const me = useQuery("settings-session", () => sessionState()).data
  if (!me || me.hasPassword) return null
  return (
    <Callout
      tone="warn"
      title={t("machines.main.password.title")}
      actions={<Act onClick={() => navigate(settingsPath("account"))}>{t("machines.main.password.do")}</Act>}
    >
      {t("machines.main.password.text")}
    </Callout>
  )
}

function Facts({ target, changes }: { target: MachineMainTarget; changes: readonly MachineMainChange[] }) {
  const after = addressAfter(target, window.location.origin, changes)
  const unknown = t("machines.phone.move.unknown")
  const things = toDo(changes, after.same)
  return (
    <>
      <Group title={t("machines.phone.move.facts")}>
        <Row label={t("machines.phone.move.bytes")} value={target.bytes > 0 ? bytes(target.bytes) : unknown} />
        <Row label={t("machines.phone.move.time")} value={target.seconds > 0 ? lasting(target.seconds) : unknown} />
        <Row
          label={t("machines.main.pause")}
          value={target.pause > 0 ? lasting(target.pause) : t("machines.phone.move.pauseUnknown")}
        />
        <Row label={t("machines.main.address.label")} value={<bdi>{after.text}</bdi>} />
      </Group>
      <section aria-label={t("machines.main.stops.title")} className="grid min-w-0 gap-2">
        <h3 className="text-title font-medium">{t("machines.main.stops.title")}</h3>
        <ul className="grid max-w-[68ch] list-disc gap-1.5 ps-5 text-sm">
          {STOPS.map((id) => (
            <li key={id}>{t(`machines.main.stops.${id}`)}</li>
          ))}
        </ul>
      </section>
      <ToDo title={t("machines.main.todo.title")} things={things} point={after.point} />
      {things.includes("passkeys") && <NoPassword />}
    </>
  )
}

const fits = (x: MachineMainTarget) => !hard(x.problems)

function Choose({
  targets,
  changes,
  reload,
}: {
  targets: readonly MachineMainTarget[]
  changes: readonly MachineMainChange[]
  reload: () => void
}) {
  const [picked, setPicked] = useState<string>()
  const [keep, setKeep] = useState(true)
  const [busy, setBusy] = useState(false)
  const target = targets.find((x) => x.machine === picked && fits(x)) ?? targets.find(fits)
  const move = (machine: string) => {
    setBusy(true)
    void attempt(() => said(() => mainMoveStart({ machine, keep })).finally(reload)).then(() => setBusy(false))
  }
  return (
    <>
      <Headline title={t("machines.main.title")} text={t(target ? "machines.main.text" : "machines.main.none")} />
      {targets.length > 0 && (
        <RadioGroup
          variant="card"
          aria-label={t("machines.phone.move.label")}
          value={target?.machine ?? ""}
          onValueChange={setPicked}
        >
          {targets.map((x) => (
            <RadioGroupItem
              key={x.machine}
              value={x.machine}
              disabled={!fits(x)}
              label={<bdi>{x.name}</bdi>}
              description={x.problems.length > 0 ? x.problems.map(mainProblem).join(". ") : t("machines.main.fits")}
            />
          ))}
        </RadioGroup>
      )}
      {target && (
        <>
          <Facts target={target} changes={changes} />
          <Group>
            <Flip
              label={t("machines.main.keep.label")}
              hint={t(keep ? "machines.main.keep.on" : "machines.main.keep.off")}
              checked={keep}
              onChange={setKeep}
            />
          </Group>
          <Quiet>{t("machines.main.todo.snapshot")}</Quiet>
        </>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {target ? (
          <Act variant="neutral" loading={busy} onClick={() => move(target.machine)}>
            {t("machines.main.do")}
          </Act>
        ) : (
          <Act variant="neutral" onClick={() => navigate(ADD_SERVER)}>
            {t("machines.list.add")}
          </Act>
        )}
        <Act onClick={() => navigate(SERVERS)}>{t("common.action.cancel")}</Act>
      </div>
    </>
  )
}

export function MoveMain({ now }: BodyProps) {
  const q = useMainMove()
  const servers = useServers().data ?? []
  if (!q.data)
    return q.error ? (
      <LoadError {...kitProps.loadError} onRetry={q.reload} />
    ) : (
      <Skeleton className="h-40 w-full rounded-xl" />
    )
  const { job, before, targets, changes } = q.data
  const here = servers.find((m) => m.main)?.name ?? t("machines.unnamed")
  if (mainMoves(job)) {
    const name = [...targets.map((x) => [x.machine, x.name]), ...servers.map((m) => [m.id, m.name])].find(
      ([id]) => id === job.to,
    )?.[1]
    return <Work job={job} name={name ?? t("machines.unnamed")} reload={q.reload} />
  }
  const moved = before?.way === "move" ? before : undefined
  return (
    <>
      {notMovedLately(job, now) && (
        <Callout
          tone="warn"
          role="status"
          title={job.status === "back" ? t("machines.main.returned", { name: here }) : t("machines.main.failed")}
        >
          {mainWhy(job.code)} {job.status === "back" && t("machines.phone.move.why.undone")}
        </Callout>
      )}
      {moved && staysBefore(moved) ? (
        <Done before={moved} changes={changes} name={here} now={now} reload={q.reload} />
      ) : (
        <>
          <Choose targets={targets} changes={changes} reload={q.reload} />
          {moved && <Quiet>{t("machines.main.copy.gone", { name: moved.name })}</Quiet>}
        </>
      )}
    </>
  )
}
