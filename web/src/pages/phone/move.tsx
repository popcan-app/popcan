import { Callout, RadioGroup, RadioGroupItem, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  phoneMove,
  phoneMoveBack,
  phoneMoveOff,
  phoneMoveStart,
  phoneMoveStop,
  type MachinePhoneBack,
  type MachinePhoneMove,
  type MachinePhoneMoveState,
  type MachinePhoneOther,
  type MachinePhoneTarget,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { bytes, shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useQuery, type Query } from "../../lib/use-query"
import { Page } from "../apps/parts"
import { Headline } from "../machines/bits"
import { hard, listed, machinesOn, problemText } from "../machines/model"
import {
  canStopPhone,
  isOff,
  leftSilent,
  lasting,
  phoneMoves,
  phonePhases,
  phoneWhy,
  saidMove,
  tooLong,
  undoneLately,
} from "../machines/move-model"
import { ADD_SERVER } from "../machines/paths"
import { Phases } from "../machines/progress"
import { phonePath } from "../phone-view"
import { Act, Ask, Group, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { AppsThere } from "./move-apps"
import { OtherPhones } from "./others"
import { PhoneHead } from "./parts"

const SLOW = 15_000
const FAST = 2_000

export function usePhoneMove(on: boolean): Query<MachinePhoneMoveState | undefined> {
  const [busy, setBusy] = useState(false)
  const q = useQuery(
    `phone-move:${on}`,
    () => (on ? phoneMove() : Promise.resolve(undefined)),
    on ? (busy ? FAST : SLOW) : 0,
  )
  const working = phoneMoves(q.data?.job)
  if (busy !== working) setBusy(working)
  return q
}

const nameIn = (state: MachinePhoneMoveState, machine: string): string =>
  state.targets.find((x) => x.machine === machine)?.name ?? t("machines.unnamed")

/** Said on the page of the phone while it moves. */
export function Moving() {
  const { data, reload } = usePhoneMove(machinesOn(useSettings()))
  if (data && waitsForOlder(data)) return <Older state={data} reload={reload} />
  if (!data || !phoneMoves(data.job)) return null
  const { job } = data
  return (
    <Callout
      tone="neutral"
      role="status"
      title={workTitle(job, nameIn(data, job.to))}
      actions={<Act onClick={() => navigate(phonePath("server"))}>{t("machines.phone.move.look")}</Act>}
    >
      {workText(job)}
    </Callout>
  )
}

const TITLES = {
  move: "machines.phone.move.working",
  reclaim: "machines.phone.move.goingBack",
  take: "machines.phone.move.taking",
} as const

const workTitle = (job: MachinePhoneMove, name: string): string => t(TITLES[job.kind], { name })

const workText = (job: MachinePhoneMove): string =>
  t(isOff(job.step) || job.kind === "reclaim" ? "machines.phone.move.off" : "machines.phone.move.on")

/** A server that may still run the phone fell silent: only the owner can say that it is off. */
function Stuck({ name, lost, reload }: { name: string; lost: boolean; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const off = () => {
    setBusy(true)
    void attempt(() => saidMove(() => phoneMoveOff()).finally(reload)).then(() => setBusy(false))
  }
  return (
    <Callout
      tone="danger"
      role="status"
      title={t("machines.phone.move.stuck.title", { name })}
      actions={
        <Act variant="neutral" loading={busy} onClick={off}>
          {t("machines.phone.move.stuck.do", { name })}
        </Act>
      }
    >
      {t(lost ? "machines.phone.back.askLostText" : "machines.phone.move.stuck.text")}{" "}
      {t("machines.phone.move.stuck.wait", { name })}
    </Callout>
  )
}

export const waitsForOlder = (state: MachinePhoneMoveState | undefined): state is MachinePhoneMoveState =>
  (state?.asks ?? []).length > 0

/** Popcan remembers less than the phone did, and only the owner can say that the server with the newer one is gone. */
export function Older({ state, reload }: { state: MachinePhoneMoveState; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const start = () => {
    setBusy(true)
    void attempt(() => saidMove(() => phoneMoveOff()).finally(reload)).then(() => setBusy(false))
  }
  return (
    <Callout
      tone="danger"
      role="status"
      title={t("machines.phone.older.title", { names: listed((state.asks ?? []).map((m) => nameIn(state, m))) })}
      actions={
        <Act variant="neutral" loading={busy} onClick={start}>
          {t("machines.phone.older.do")}
        </Act>
      }
    >
      {t("machines.phone.older.text")}
    </Callout>
  )
}

/** A move of the phone that runs. */
export function MoveWork({
  job,
  nameOf,
  reload,
}: {
  job: MachinePhoneMove
  nameOf: (machine: string) => string
  reload: () => void
}) {
  const [asked, setAsked] = useState(false)
  const to = nameOf(job.to)
  const lost = leftSilent(job)
  const stop = () => void attempt(() => saidMove(() => phoneMoveStop()).finally(reload))
  return (
    <>
      <Headline status="busy" title={workTitle(job, to)} text={workText(job)} />
      {job.code === "off" && <Stuck name={lost ? nameOf(job.from) : to} lost={lost} reload={reload} />}
      <Phases phases={phonePhases(to)} work={job}>
        {job.code !== "" && job.code !== "off" && (
          <p className="max-w-[62ch] text-sm">
            {job.code === "away" ? t("machines.phone.move.waits") : phoneWhy(job.code)}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
          <span role={job.stopping ? "status" : undefined}>
            {t(job.stopping ? "machines.phone.move.stopping" : "machines.phone.move.leave")}
          </span>
          {canStopPhone(job) && (
            <Act onClick={job.kind === "move" ? () => setAsked(true) : stop}>
              {t(job.kind === "move" ? "machines.phone.move.stop.do" : "common.action.cancel")}
            </Act>
          )}
        </div>
      </Phases>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("machines.phone.move.stop.title")}
        description={t("machines.phone.move.stop.text", { name: nameOf(job.from) })}
        confirm={t("machines.phone.move.stop.do")}
        tone="primary"
        onConfirm={stop}
      />
    </>
  )
}

/** Why the last move did not end where it should. */
export function MoveNotice({ job, name, now }: { job: MachinePhoneMove | undefined; name: string; now: number }) {
  if (!undoneLately(job, now)) return null
  const back = job.status === "back"
  return (
    <Callout
      tone="warn"
      role="status"
      title={back ? t("machines.phone.move.returned", { name }) : t("machines.phone.move.failed")}
      actions={<Act onClick={() => navigate(phonePath("move"))}>{t("machines.phone.move.again")}</Act>}
    >
      {phoneWhy(job.code)} {back && t("machines.phone.move.why.undone")}
    </Callout>
  )
}

export function PhoneWayBack({
  back,
  name,
  now,
  reload,
}: {
  back: MachinePhoneBack
  name: string
  now: number
  reload: () => void
}) {
  const [asked, setAsked] = useState(false)
  const when = saidWhen(back.since, now)
  const date = back.until > 0 ? shortDate(back.until) : undefined
  const label = t("machines.phone.back.label", { name })
  const hint = back.loses
    ? date
      ? t("machines.phone.back.lostHint", { date, when })
      : t("machines.phone.back.lostHintOpen", { when })
    : date
      ? t("machines.phone.back.hint", { date })
      : t("machines.phone.back.hintOpen")
  return (
    <Group title={t("machines.phone.back.title")}>
      <Row label={label} hint={hint}>
        <Act aria-label={label} onClick={() => setAsked(true)}>
          {t("machines.phone.back.do")}
        </Act>
      </Row>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={back.loses ? t("machines.phone.back.askLost", { name, when }) : t("machines.phone.back.ask")}
        description={t(back.loses ? "machines.phone.back.askLostText" : "machines.phone.back.askText")}
        confirm={t(back.loses ? "machines.phone.back.confirmLost" : "machines.phone.back.do")}
        tone={back.loses ? "danger" : "primary"}
        onConfirm={() => void attempt(() => saidMove(() => phoneMoveBack()).finally(reload))}
      />
    </Group>
  )
}

function Facts({ target, from }: { target: MachinePhoneTarget; from: string }) {
  const long = tooLong(target)
  const unknown = t("machines.phone.move.unknown")
  const know = [
    t("machines.phone.move.know.tasks"),
    t("machines.phone.move.know.banks"),
    ...(target.main ? [] : [t("machines.phone.move.know.logins")]),
    t("machines.phone.move.know.back", { name: from }),
    ...(target.way ? [t("machines.phone.move.know.way", { name: target.name })] : []),
  ]
  const time = target.seconds > 0 ? lasting(target.seconds) : unknown
  return (
    <>
      <Group title={t("machines.phone.move.facts")}>
        <Row label={t("machines.phone.move.bytes")} value={target.bytes > 0 ? bytes(target.bytes) : unknown} />
        <Row
          label={t("machines.phone.move.time")}
          value={target.way && target.seconds > 0 ? t("machines.phone.move.timeLess", { time }) : time}
        />
        <Row
          label={t("machines.phone.move.pause")}
          value={target.pause > 0 ? lasting(target.pause) : t("machines.phone.move.pauseUnknown")}
        />
      </Group>
      {long && (
        <Callout tone="warn" title={t(`machines.phone.move.${long}.title`)}>
          {t(`machines.phone.move.${long}.text`, { time: lasting(long === "slow" ? target.seconds : target.pause) })}
        </Callout>
      )}
      <section aria-label={t("machines.phone.move.know.title")} className="grid min-w-0 gap-2">
        <h3 className="text-title font-medium">{t("machines.phone.move.know.title")}</h3>
        <ul className="grid max-w-[68ch] list-disc gap-1.5 ps-5 text-sm">
          {know.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      </section>
    </>
  )
}

function Choose({
  targets,
  taken,
  reload,
}: {
  targets: readonly MachinePhoneTarget[]
  taken: readonly MachinePhoneOther[]
  reload: () => void
}) {
  const others = targets.filter((x) => !x.here)
  const [picked, setPicked] = useState<string>()
  const [busy, setBusy] = useState(false)
  const value = picked ?? others.find((x) => !hard(x.problems))?.machine ?? ""
  const target = others.find((x) => x.machine === value && !hard(x.problems))
  const from = targets.find((x) => x.here)?.name ?? t("machines.unnamed")
  const move = () => {
    setBusy(true)
    void attempt(async () => {
      await saidMove(() => phoneMoveStart({ machine: value }))
      reload()
      navigate(phonePath("server"), true)
    }).then(() => setBusy(false))
  }
  return (
    <>
      <Headline
        title={t("machines.phone.move.title")}
        text={t(target ? "machines.phone.move.text" : "machines.phone.move.none", { name: from })}
      />
      {others.length > 0 && (
        <RadioGroup variant="card" aria-label={t("machines.phone.move.label")} value={value} onValueChange={setPicked}>
          {others.map((x) => (
            <RadioGroupItem
              key={x.machine}
              value={x.machine}
              disabled={hard(x.problems) !== undefined}
              label={<bdi>{x.name}</bdi>}
              description={
                x.problems.length > 0
                  ? x.problems.map(problemText).join(". ")
                  : t(x.main ? "machines.phone.place.here" : "machines.phone.place.fits")
              }
            />
          ))}
        </RadioGroup>
      )}
      <OtherPhones
        others={taken}
        nameOf={(machine) => targets.find((x) => x.machine === machine)?.name ?? t("machines.unnamed")}
        reload={reload}
      />
      {target && <Facts target={target} from={from} />}
      {target?.crosses && <AppsThere key={target.machine} machine={target.machine} />}
      <div className="flex flex-wrap items-center gap-2">
        {target ? (
          <Act variant="neutral" loading={busy} onClick={move}>
            {t("machines.phone.move.do")}
          </Act>
        ) : (
          <Act variant="neutral" onClick={() => navigate(ADD_SERVER)}>
            {t("machines.list.add")}
          </Act>
        )}
        <Act onClick={() => navigate(phonePath("server"))}>{t("common.action.cancel")}</Act>
      </div>
    </>
  )
}

export function MovePage() {
  const settings = useSettings()
  const on = machinesOn(settings)
  const q = usePhoneMove(on)
  return (
    <>
      <PhoneHead
        title={t("machines.phone.move.title")}
        above={{ label: t("machines.phone.place.title"), href: phonePath("server") }}
      />
      <Page>
        {settings.ready && !on ? (
          <Quiet>{t("machines.error.off")}</Quiet>
        ) : (
          <Loaded q={q}>
            {(state) =>
              !state ? (
                <Skeleton className="h-40 w-full rounded-xl" />
              ) : waitsForOlder(state) ? (
                <Older state={state} reload={q.reload} />
              ) : phoneMoves(state.job) ? (
                <MoveWork job={state.job} nameOf={(machine) => nameIn(state, machine)} reload={q.reload} />
              ) : state.targets.length === 0 ? (
                <Quiet>{t("machines.error.notBuilt")}</Quiet>
              ) : (
                <Choose
                  targets={state.targets}
                  taken={(state.others ?? []).filter((o) => !o.known)}
                  reload={q.reload}
                />
              )
            }
          </Loaded>
        )}
      </Page>
    </>
  )
}
