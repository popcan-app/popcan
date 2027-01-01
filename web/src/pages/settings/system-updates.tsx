import { useState } from "react"
import {
  releaseGet,
  releaseLook,
  systemMachineRestart,
  systemUpdates,
  systemUpdatesCheck,
  systemUpdatesInstall,
  type ReleaseStatus,
  type SystemMachine,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { ServerCommand } from "../../auth/frame"
import { Command } from "../backups/bits"
import { PREPARE, said, SETUP } from "../machines/model"
import { Fold } from "./fold"
import { Act, Ask, Dlg, Group, Row } from "./quiet"
import { saidWhen } from "./said"
import { inTheWay, UPDATE_ERRORS, updateHint, type UpdateAct, type UpdateHead } from "./system-updates-model"

const SLOW = 30_000
const FAST = 2_000

/** The updates of every server. While one is at work it is asked often, also when the server is away for its restart. */
export function useUpdates(now: number) {
  const [busy, setBusy] = useState(false)
  const q = useQuery("system-updates", () => systemUpdates(), busy ? FAST : SLOW)
  const doing = q.data?.machines.some((m) => m.doing !== undefined) ?? false
  if (doing !== busy) setBusy(doing)
  const goneMs = q.error && q.updated !== undefined ? Math.max(0, now - q.updated) : 0
  return { machines: q.data?.machines, reload: q.reload, goneMs }
}

export const machineOf = (machines: readonly SystemMachine[] | undefined, id?: string) =>
  machines?.find((m) => (id === undefined ? m.main : m.machine === id))

export const SetupCommand = ({ helper }: { helper: boolean }) =>
  helper ? <Command text={PREPARE} /> : <ServerCommand>{SETUP}</ServerCommand>

const LABEL = {
  install: "settings.system.updates.install",
  restart: "settings.system.updates.restart",
  quiet: "settings.system.updates.quiet",
  not: "settings.system.updates.not",
  look: "settings.system.updates.look",
} as const

export function UpdateActs({ m, head, reload }: { m: SystemMachine; head: UpdateHead; reload: () => void }) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState<UpdateAct>()
  const { hard, used } = inTheWay(m)
  const which = m.machine ? { machine: m.machine } : {}
  const run = (act: UpdateAct, what: () => Promise<unknown>) => {
    setBusy(act)
    void attempt(() => said(what, UPDATE_ERRORS)).then(() => {
      setBusy(undefined)
      reload()
    })
  }
  const press: Record<UpdateAct, () => void> = {
    install: () => run("install", () => systemUpdatesInstall(which)),
    look: () => run("look", () => systemUpdatesCheck(which)),
    quiet: () => run("quiet", () => systemMachineRestart({ ...which, when: "quiet" })),
    not: () => run("not", () => systemMachineRestart({ ...which, when: "not" })),
    restart: () => setAsking(true),
  }
  const close = () => setAsking(false)
  return (
    <>
      {head.acts.map((act, i) => (
        <Act
          key={act}
          variant={i === 0 ? "neutral" : "ghost"}
          loading={busy === act}
          disabled={busy !== undefined && busy !== act}
          onClick={press[act]}
        >
          {t(head.again && i === 0 ? "settings.system.updates.again" : LABEL[act])}
        </Act>
      ))}
      {asking && hard && (
        <Dlg
          onClose={close}
          title={t("settings.system.updates.ask.busy")}
          description={t("settings.system.updates.ask.busyText", { names: hard })}
          footer={
            <Act variant="neutral" onClick={close}>
              {t("settings.system.updates.ask.close")}
            </Act>
          }
        />
      )}
      <Ask
        open={asking && !hard}
        onClose={close}
        tone={used ? "danger" : "primary"}
        title={
          m.main || !m.name
            ? t("settings.system.updates.ask.title")
            : t("settings.system.updates.ask.nameTitle", { name: m.name })
        }
        description={[
          t(m.main ? "settings.system.updates.ask.text" : "settings.system.updates.ask.otherText"),
          ...(used ? [t("settings.system.updates.ask.used", { names: used })] : []),
        ].join(" ")}
        confirm={t(used ? "settings.system.updates.ask.cut" : "settings.system.updates.restart")}
        onConfirm={() => {
          close()
          run("restart", () => systemMachineRestart({ ...which, when: "now", ...(used && { anyway: true }) }))
        }}
      />
    </>
  )
}

/** What a server says about its system: what waits, what runs and when Alpine was asked. */
export function UpdateRows({
  m,
  now,
  looks,
  reload,
}: {
  m: SystemMachine
  now: number
  /** The head has the button already */
  looks: boolean
  reload: () => void
}) {
  if (m.state === "unknown")
    return (
      <Group title={t("settings.system.updates.title")}>
        <Row label={t("settings.system.updates.alpine")} hint={t("settings.system.updates.unknown")} />
        <SetupCommand helper={!m.main} />
      </Group>
    )
  if (!m.alpine) return null
  const last = m.last && m.last.do !== "look" && m.last.code === "ok" ? m.last.endedAt : undefined
  return (
    <Group title={t("settings.system.updates.title")}>
      <Row
        label={t("settings.system.updates.alpine")}
        hint={
          m.updates.length > 0
            ? t("settings.system.updates.waiting", { count: m.updates.length })
            : m.checkedAt > 0 && !m.restart && t("settings.system.updates.none")
        }
        value={m.alpine}
      />
      {m.updates.length > 0 && (
        <Fold title={t("settings.system.updates.inside")}>
          {m.updates.map((u) => (
            <Row key={u.name} label={<bdi>{u.name}</bdi>} hint={updateHint(u)} />
          ))}
        </Fold>
      )}
      <Row label={t("settings.system.updates.kernel")} value={m.kernel} />
      {last !== undefined && <Row label={t("settings.system.updates.last")} value={saidWhen(last, now)} />}
      <Row
        label={t("settings.system.updates.looked")}
        hint={m.checkedAt > 0 ? saidWhen(m.checkedAt, now) : t("settings.system.updates.never")}
      >
        {looks && m.state === "works" && !m.doing && (
          <UpdateActs m={m} head={{ weight: "plain", status: "off", title: "", acts: ["look"] }} reload={reload} />
        )}
      </Row>
    </Group>
  )
}

const COMMAND = "popcan-server"

export const useRelease = () => useQuery("release", () => releaseGet())

export function releaseHead(r: ReleaseStatus | undefined) {
  if (r?.problem === "signature")
    return {
      status: "warn" as const,
      title: t("settings.system.release.signature.title"),
      text: t("settings.system.release.signature.text"),
    }
  if (!r?.next) return undefined
  return {
    status: "warn" as const,
    title: t("settings.system.release.title"),
    text: (
      <>
        {t("settings.system.release.text")} <code className="font-mono select-all">{COMMAND}</code>
      </>
    ),
  }
}

export function releaseText(r: ReleaseStatus | undefined, now: number): string | undefined {
  if (!r) return undefined
  if (r.kind === "own") return t("settings.system.release.own")
  if (r.next)
    return r.next.version
      ? t("settings.system.release.next", { version: r.next.version })
      : t("settings.system.release.nextPlain")
  if (r.problem === "signature") return t("settings.system.release.signature.title")
  if (r.problem === "away") return t("settings.system.release.away")
  return r.checkedAt ? t("settings.system.release.newest", { when: saidWhen(r.checkedAt, now) }) : undefined
}

export function ReleaseLook({ reload }: { reload: () => void }) {
  const [busy, setBusy] = useState(false)
  return (
    <Act
      loading={busy}
      onClick={() => {
        setBusy(true)
        void attempt(() => releaseLook()).then(() => {
          setBusy(false)
          reload()
        })
      }}
    >
      {t("settings.system.updates.look")}
    </Act>
  )
}
