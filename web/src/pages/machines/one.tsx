import { Meter } from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { ChevronDown } from "lucide-react"
import { useId, useState } from "react"
import {
  machinesExitPut,
  machinesUpdate,
  machinesUses,
  type MachineServer,
  type MachineServerDetail,
  type MachineUse,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { bytes, dateTime } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { useShellStatus } from "../../shell/status"
import type { BodyProps } from "../settings/body"
import { phonePath } from "../phone-view"
import { serverAppPath } from "../server-apps/paths"
import { settingsPath } from "../settings/map"
import { Act, Ask, Flip, Group, NoRows, OpenRow, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { machineOf, SetupCommand, UpdateActs, UpdateRows, useUpdates } from "../settings/system-updates"
import { updateHead } from "../settings/system-updates-model"
import { Headline, Mark, useServer, useServerHead } from "./bits"
import { goingOut, inUse, listed, oneHead, said, usedName } from "./model"
import { NameDialog } from "./name"
import { checksPath, lostPath, MOVE_MAIN, removePath } from "./paths"

const LOOK_MS = 30_000

function Room({ m, now }: { m: MachineServer; now: number }) {
  const parts = [
    { id: "memory", all: m.room.memory, free: m.room.memoryFree },
    { id: "disk", all: m.room.disk, free: m.room.diskFree },
  ] as const
  return (
    <Group
      title={
        m.state === "away"
          ? t("machines.one.room.old", { when: saidWhen(m.seenAt, now) })
          : t("machines.one.room.title")
      }
    >
      {parts.map(({ id, all, free }) => {
        const label = t(`machines.one.room.${id}`)
        const text = all > 0 ? t("machines.one.room.free", { free: bytes(free), total: bytes(all) }) : undefined
        return (
          <div key={id} className="grid min-w-0 gap-2 py-3">
            <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-4 text-sm">
              <span className="font-medium">{label}</span>
              <span className="text-muted-foreground tabular-nums">{text ?? t("machines.one.unknown")}</span>
            </div>
            {text && (
              <Meter
                value={all - free}
                max={all}
                label={label}
                valueText={text}
                tone={m.tight.includes(id) ? "warn" : "primary"}
                className="h-1.5"
              />
            )}
          </div>
        )
      })}
      <OpenRow label={t("disks.link.all")} hint={t("disks.link.hint")} href={settingsPath("system/disks")} />
    </Group>
  )
}

function Runs({ m }: { m: MachineServer }) {
  const hint = m.state === "away" ? t("machines.one.runs.unseen") : undefined
  return (
    <Group title={t("machines.one.runs.title")}>
      {m.main && <Row label={t("machines.one.runs.popcan")} hint={t("machines.one.runs.popcanText")} />}
      {m.phone && <OpenRow label={t("machines.one.runs.phone")} hint={hint} href={phonePath("server")} />}
      {m.apps.map((a) => (
        <OpenRow key={a.id} label={<bdi>{a.title}</bdi>} hint={hint} href={serverAppPath(a.id)} />
      ))}
      {!m.main && !inUse(m) && <NoRows>{t("machines.one.runs.none")}</NoRows>}
    </Group>
  )
}

const HAPPENS = { phone: "goesOn", app: "goesOn", exit: "offline", routed: "offline", task: "waits" } as const

const hasWords = (u: MachineUse): u is MachineUse & { kind: keyof typeof HAPPENS } => u.kind in HAPPENS

/** What the owner loses while a server is away. */
function Meanwhile({ machine }: { machine: string }) {
  const uses =
    useQuery(`machine-uses:${machine}`, () => machinesUses({ machine }), LOOK_MS).data?.filter(hasWords) ?? []
  if (uses.length === 0) return null
  return (
    <Group title={t("machines.one.needs.title")}>
      {uses.map((u) => (
        <Row
          key={`${u.kind}:${u.id}`}
          label={<bdi>{usedName(u)}</bdi>}
          hint={t(`machines.one.needs.${HAPPENS[u.kind]}`)}
        />
      ))}
    </Group>
  )
}

function Exit({ m, reload }: { m: MachineServer; reload: () => void }) {
  const [asked, setAsked] = useState<{ on: boolean; apps: string[] }>()
  const { name } = m
  const put = (on: boolean) =>
    void attempt(async () => {
      await said(() => machinesExitPut({ machine: m.id }, { on }))
      reload()
    })
  const flip = (on: boolean) => {
    if (on) {
      setAsked({ on, apps: [] })
      return
    }
    void attempt(async () => {
      const apps = goingOut(await said(() => machinesUses({ machine: m.id })))
      if (apps.length > 0) setAsked({ on, apps })
      else put(on)
    })
  }
  if (m.phone && !m.exit) return <Row label={t("machines.exit.label")} hint={t("machines.exit.phone")} />
  return (
    <>
      <Flip
        label={t("machines.exit.label")}
        hint={t(m.exit ? "machines.exit.on" : "machines.exit.off")}
        checked={m.exit}
        disabled={m.state === "leaving"}
        onChange={flip}
      />
      <Ask
        open={asked !== undefined}
        onClose={() => setAsked(undefined)}
        title={t(asked?.on === false ? "machines.exit.stop.title" : "machines.exit.ask.title", { name })}
        description={
          asked?.on === false
            ? t("machines.exit.stop.text", { apps: listed(asked.apps), count: asked.apps.length })
            : t("machines.exit.ask.text", { name })
        }
        confirm={t(asked?.on === false ? "machines.exit.stop.confirm" : "machines.exit.ask.confirm")}
        tone={asked?.on === false ? "danger" : "primary"}
        onConfirm={() => asked && put(asked.on)}
      />
    </>
  )
}

function Hood({ m }: { m: MachineServerDetail }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const here = useShellStatus().data?.version
  const unknown = t("machines.one.unknown")
  const kind = m.arch === "amd64" ? t("machines.one.hood.amd") : "ARM"
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
        className="flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start text-title font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <span className="flex-1">{t("machines.one.hood.title")}</span>
        <ChevronDown
          aria-hidden
          className={`size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none ${open ? "rotate-180" : ""}`}
        />
      </button>
      <Collapse id={id} open={open}>
        <div className="divide-y divide-border border-y border-border">
          <Row
            label={t("machines.one.hood.popcan")}
            value={
              m.version && m.version === here
                ? t("machines.one.hood.same", { version: m.version })
                : m.version || unknown
            }
          />
          <Row
            label={t("machines.one.hood.processor")}
            value={m.arch && m.cpus > 0 ? t("machines.one.hood.cores", { kind, count: m.cpus }) : unknown}
          />
          <Row label={t("machines.way.label")} value={t(`machines.way.${m.way}`)} />
          {!m.main && <Row label={t("machines.one.hood.joined")} value={dateTime(m.joinedAt)} />}
          {m.from && <Row label={t("machines.one.hood.from")} value={<bdi dir="ltr">{m.from}</bdi>} />}
        </div>
      </Collapse>
    </div>
  )
}

function Connection({ m, now }: { m: MachineServer; now: number }) {
  const away = m.state === "away" || m.way === "none"
  return (
    <OpenRow
      label={t("machines.way.label")}
      hint={away ? t("machines.way.last", { when: saidWhen(m.seenAt, now) }) : t(`machines.way.${m.way}`)}
      value={
        <Mark status={away ? "error" : m.way === "panel" ? "warn" : "ok"}>
          {t(away ? "machines.way.none" : m.way === "panel" ? "machines.way.state.slower" : "machines.way.state.good")}
        </Mark>
      }
      href={checksPath(m.id)}
    />
  )
}

export function OneServer({ item = "", now }: BodyProps) {
  const { q, instead } = useServer(item)
  const [naming, setNaming] = useState(false)
  const [busy, setBusy] = useState(false)
  const updates = useUpdates(now)
  const m = q.data
  useServerHead(m?.name)
  if (instead || !m) return instead
  const away = m.state === "away"
  const update = () => {
    setBusy(true)
    void attempt(() => said(() => machinesUpdate({ machine: m.id }))).then(() => {
      setBusy(false)
      q.reload()
    })
  }
  const head = oneHead(m, now)
  const system = m.main ? undefined : machineOf(updates.machines, m.id)
  const waits = system && updateHead(system, now, away ? now - m.seenAt * 1000 : updates.goneMs)
  return (
    <>
      <Headline {...head}>
        {m.state === "outdated" && !m.main ? (
          <Act variant="neutral" loading={busy} onClick={update}>
            {t("machines.one.outdated.action")}
          </Act>
        ) : m.state === "works" && m.way === "panel" ? (
          <Act onClick={() => navigate(checksPath(m.id))}>{t("machines.one.slow.look")}</Act>
        ) : null}
      </Headline>
      {system && waits && (
        <Headline status={waits.status} title={waits.title} text={waits.text}>
          {waits.setup && (
            <div className="w-full min-w-0">
              <SetupCommand helper />
            </div>
          )}
          {waits.acts.length > 0 && <UpdateActs m={system} head={waits} reload={updates.reload} />}
        </Headline>
      )}
      {away && (
        <Headline title={t("machines.one.away.first")} text={t("machines.one.away.firstText")}>
          <Act onClick={() => navigate(lostPath(m.id))}>{t("machines.one.away.gone")}</Act>
        </Headline>
      )}
      <Runs m={m} />
      {away && <Meanwhile machine={m.id} />}
      <Room m={m} now={now} />
      {system && <UpdateRows m={system} now={now} looks={!waits?.acts.includes("look")} reload={updates.reload} />}
      <Group title={t("machines.one.settings.title")}>
        {!m.main && <Connection m={m} now={now} />}
        <Exit m={m} reload={q.reload} />
        <Row label={t("machines.one.name.label")} hint={<bdi>{m.name}</bdi>}>
          <Act aria-label={t("machines.one.name.dialog")} onClick={() => setNaming(true)}>
            {t("machines.one.name.change")}
          </Act>
        </Row>
        {m.main && <OpenRow label={t("machines.main.title")} hint={t("machines.main.row.hint")} href={MOVE_MAIN} />}
        {!m.main && m.state !== "leaving" && (
          <OpenRow
            label={t("machines.one.remove.label")}
            hint={t(
              away ? "machines.one.remove.away" : inUse(m) ? "machines.one.remove.busy" : "machines.one.remove.empty",
            )}
            href={away ? lostPath(m.id) : removePath(m.id)}
          />
        )}
      </Group>
      <Hood m={m} />
      {naming && <NameDialog machine={m.id} name={m.name} onClose={() => setNaming(false)} onDone={q.reload} />}
    </>
  )
}
