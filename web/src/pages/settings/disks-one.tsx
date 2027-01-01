import { useMemo, useState } from "react"
import {
  disksCheck,
  disksClose,
  disksForget,
  disksGuest,
  disksGuestClose,
  disksSet,
  disksUse,
  type Disk,
  type DiskChange,
  type DiskOrder,
  type DiskServer,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { Headline } from "../machines/bits"
import type { BodyProps } from "./body"
import {
  backupText,
  canForget,
  canTakeOut,
  diskKey,
  diskName,
  diskSaid,
  diskSize,
  isConnected,
  isGoing,
  isSeveral,
  missed,
  namesOn,
  orderOn,
  reasonText,
  shortName,
  thingPath,
  usedFor,
  type Use,
} from "./disks-model"
import { DiskNameField, DriveFacts, Going, GuestNames, History, Missed, order, useDisks } from "./disks-parts"
import { useHead } from "./head"
import { settingsPath } from "./map"
import { Act, Ask, Dlg, DlgActions, Flip, Group, NoRows, OpenRow, Pick, Row } from "./quiet"
import { saidWhen } from "./said"

const LIST = settingsPath("system/disks")
const USES = ["backups", "large", "none"] as const satisfies readonly Use[]

export const GoneDisk = () => (
  <Headline title={t("disks.gone.title")} text={t("disks.gone.text")}>
    <Act onClick={() => navigate(LIST)}>{t("disks.gone.back")}</Act>
  </Headline>
)

export function useDiskHead(title: string | undefined) {
  useHead(
    useMemo(
      () => ({
        title: title ?? t("settings.map.disk.label"),
        parent: { label: t("settings.map.disks.label"), onBack: () => navigate(LIST) },
      }),
      [title],
    ),
  )
}

function Things({ d, now }: { d: Disk; now: number }) {
  return (
    <Group
      title={t(d.free >= 0 ? "disks.on.title" : "disks.on.old")}
      description={d.unclear ? t("disks.on.unclear") : undefined}
    >
      {d.things.length === 0 && !d.unclear && <NoRows>{t("disks.on.none")}</NoRows>}
      {d.things.map((x) => {
        const props = {
          label: <bdi>{shortName(x)}</bdi>,
          hint: [
            (x.kind === "app" || x.kind === "shared" || x.kind === "storage") && t(`disks.thing.${x.kind}`),
            backupText(x, now),
          ]
            .filter(Boolean)
            .join(" · "),
          value: x.bytes < 0 ? t("disks.thing.size") : diskSize(x.bytes),
        }
        const key = `${x.kind}:${x.id ?? x.title}`
        const href = thingPath(x)
        return href ? <OpenRow key={key} {...props} href={href} /> : <Row key={key} {...props} />
      })}
    </Group>
  )
}

function HealthRows({
  d,
  still,
  now,
  run,
}: {
  d: Disk
  still: boolean
  now: number
  run: (what: () => Promise<DiskOrder | void>) => void
}) {
  const asked = Math.max(0, ...d.drives.map((x) => x.lookedAt ?? 0))
  const can = !d.main && d.state === "here" && !d.work
  return (
    <Group title={t("disks.health.title")}>
      <Row
        label={t(`disks.health.${d.health}`)}
        hint={[
          ...d.why.map(reasonText),
          ...(asked > 0 ? [t("disks.health.asked", { when: saidWhen(asked, now) })] : []),
        ].join(" · ")}
      />
      {(can || d.checked) && !d.main ? (
        <Row
          label={t("disks.check.label")}
          hint={d.checked ? t("disks.check.last", { when: saidWhen(d.checked, now) }) : t("disks.check.hint")}
        >
          {can && (
            <Act disabled={!still} onClick={() => run(() => disksCheck({ id: d.id }))}>
              {t("disks.check.do")}
            </Act>
          )}
        </Row>
      ) : null}
    </Group>
  )
}

const Damaged = ({ files }: { files: readonly string[] }) => (
  <Group title={t("disks.damaged.title")} description={t("disks.damaged.text")}>
    <ul className="grid min-w-0 gap-1.5 py-3 text-sm">
      {files.map((f) => (
        <li key={f} dir="ltr" className="min-w-0 text-start [overflow-wrap:anywhere]">
          {f}
        </li>
      ))}
    </ul>
  </Group>
)

function Rename({ d, onClose, save }: { d: Disk; onClose: () => void; save: (name: string) => Promise<boolean> }) {
  const [name, setName] = useState(d.name)
  const [busy, setBusy] = useState(false)
  return (
    <Dlg
      onClose={onClose}
      title={t("disks.name.label")}
      footer={
        <DlgActions
          onCancel={onClose}
          label={t("common.action.save")}
          form="disk-name"
          busy={busy}
          disabled={name.trim() === ""}
        />
      }
    >
      <form
        id="disk-name"
        onSubmit={(e) => {
          e.preventDefault()
          setBusy(true)
          void save(name.trim()).then(() => setBusy(false))
        }}
      >
        <DiskNameField value={name} onChange={setName} />
      </form>
    </Dlg>
  )
}

function TakeOut({ d, name, onClose, onDo }: { d: Disk; name: string; onClose: () => void; onDo: () => void }) {
  if (d.unclear)
    return (
      <Dlg
        onClose={onClose}
        title={t("disks.out.unclear")}
        description={t("disks.error.unclear")}
        footer={<Act onClick={onClose}>{t("common.action.close")}</Act>}
      />
    )
  const used = d.things.length > 0
  return (
    <Ask
      open
      onClose={onClose}
      tone={used ? "danger" : "primary"}
      title={t("disks.out.title", { name })}
      description={used ? t("disks.out.used", { names: namesOn(d) }) : t("disks.out.empty")}
      confirm={t(used ? "disks.out.anyway" : "disks.out.do")}
      onConfirm={onDo}
    />
  )
}

type Asking = "name" | "out" | "forget" | "older"

function One({ s, d, name, now, reload }: { s: DiskServer; d: Disk; name: string; now: number; reload: () => void }) {
  const [asking, setAsking] = useState<Asking>()
  const [busy, setBusy] = useState(false)
  const [given, setGiven] = useState<number>()
  const close = () => setAsking(undefined)
  const which = s.machine ? { machine: s.machine } : {}
  const run = (what: () => Promise<DiskOrder | void>) => {
    close()
    setBusy(true)
    void order(async () => {
      const o = await what()
      if (o) setGiven(o.number)
    }, reload).then(() => setBusy(false))
  }
  const works = s.state === "works"
  const mine = d.main ? undefined : orderOn(s, d, given)
  const still = works && !busy && !isGoing(s.order)
  const head = diskSaid(d, name)
  const change = (next: { name?: string; use?: Use; comes?: boolean }): DiskChange => ({
    name: next.name ?? d.name,
    ...usedFor(next.use ?? d.usedFor ?? "none"),
    comes: next.comes ?? d.comes,
  })
  const set = (next: Parameters<typeof change>[0]) => run(() => disksSet({ id: d.id }, change(next)))
  const [drive] = d.drives
  const guest = s.guest && d.drives.some((x) => x.print === s.guest?.print) ? s.guest : undefined
  const sick = d.state === "broken" || d.state === "read-only" || d.health === "soon"
  return (
    <>
      {isGoing(mine) ? (
        <Going o={mine} />
      ) : (
        <Headline
          status={works ? head.status : "off"}
          title={works ? head.title : serverTitle(s)}
          text={works ? head.text : t("disks.server.awayText", { when: saidWhen(s.at, now) })}
        >
          {works && d.state === "closed" && isConnected(d) && (
            <Act disabled={!still} onClick={() => run(() => disksUse({ id: d.id }, which))}>
              {t("disks.again.do")}
            </Act>
          )}
          {works && d.state === "older" && (
            <Act disabled={!still} onClick={() => setAsking("older")}>
              {t("disks.older.do")}
            </Act>
          )}
          {works && d.state === "broken" && drive?.print && !guest && (
            <Act
              variant="neutral"
              disabled={!still}
              onClick={() => run(() => disksGuest({ ...which, print: drive.print! }))}
            >
              {t("disks.guest.still")}
            </Act>
          )}
          {works && sick && <Act onClick={() => navigate("/backups")}>{t("disks.backups")}</Act>}
        </Headline>
      )}
      {works && <Missed of={missed(mine, now)} />}
      {d.work && (
        <Headline
          status="busy"
          title={t("disks.work.check", { name })}
          text={[
            ...(d.work.percent >= 0 ? [`${t("disks.work.percent", { percent: d.work.percent })}.`] : []),
            t("disks.work.checkText"),
          ].join(" ")}
        />
      )}
      {guest && (
        <>
          <GuestNames guest={guest} />
          <Act className="justify-self-start" disabled={!still} onClick={() => run(() => disksGuestClose(which))}>
            {t("disks.guest.close")}
          </Act>
        </>
      )}
      <Things d={d} now={now} />
      {d.state === "here" && <HealthRows d={d} still={still} now={now} run={run} />}
      {d.damaged.length > 0 && <Damaged files={d.damaged} />}
      {!d.main && works && (
        <Group title={t("disks.settings.title")}>
          <Row label={t("disks.name.label")} hint={<bdi>{d.name}</bdi>}>
            <Act disabled={busy} onClick={() => setAsking("name")}>
              {t("common.action.rename")}
            </Act>
          </Row>
          <Pick
            label={t("disks.for.label")}
            hint={t("disks.for.hint")}
            value={d.usedFor ?? "none"}
            disabled={busy}
            onValueChange={(v) => set({ use: v as Use })}
            options={USES.map((u) => ({ value: u, label: t(`disks.for.${u}`) }))}
          />
          <Flip
            label={t("disks.comes.label")}
            hint={t("disks.comes.hint")}
            checked={d.comes}
            disabled={busy}
            onChange={(comes) => set({ comes })}
          />
          {canTakeOut(d) && (
            <Row label={t("disks.out.label")} hint={t("disks.out.hint")}>
              <Act disabled={!still} onClick={() => setAsking("out")}>
                {t("disks.out.label")}
              </Act>
            </Row>
          )}
          {canForget(d) && (
            <Row label={t("disks.forget.label")} hint={t("disks.forget.hint")}>
              <Act disabled={!still} onClick={() => setAsking("forget")}>
                {t("disks.forget.do")}
              </Act>
            </Row>
          )}
        </Group>
      )}
      <div className="grid divide-y divide-border border-y border-border">
        {drive && <DriveFacts d={drive} type={drive.parts.find((p) => p.disk === d.id)?.type} />}
        {!d.main && <History disk={d.id} now={now} />}
      </div>
      {asking === "name" && (
        <Rename
          d={d}
          onClose={close}
          save={(next) =>
            order(async () => {
              await disksSet({ id: d.id }, change({ name: next }))
              close()
            }, reload)
          }
        />
      )}
      {asking === "out" && (
        <TakeOut
          d={d}
          name={name}
          onClose={close}
          onDo={() => run(() => disksClose({ id: d.id }, d.things.length > 0 ? { anyway: true } : {}))}
        />
      )}
      <Ask
        open={asking === "forget"}
        onClose={close}
        title={t("disks.forget.title", { name })}
        description={[
          t("disks.forget.text"),
          ...(d.things.length > 0 ? [t("disks.forget.used", { names: namesOn(d) })] : []),
        ].join(" ")}
        confirm={t("disks.forget.do")}
        onConfirm={() => run(() => disksForget({ id: d.id }))}
      />
      <Ask
        open={asking === "older"}
        onClose={close}
        title={t("disks.older.title", { name })}
        description={d.changed ? t("disks.older.textAt", { when: saidWhen(d.changed, now) }) : t("disks.older.text")}
        confirm={t("disks.older.do")}
        onConfirm={() => run(() => disksUse({ id: d.id }, { ...which, accept: "older" }))}
      />
    </>
  )
}

const serverTitle = (s: DiskServer) =>
  s.state === "away"
    ? t("disks.server.away", { name: s.name })
    : s.name
      ? t("disks.server.unknownOf", { name: s.name })
      : t("disks.server.unknown")

export function OneDisk({ item = "", now }: BodyProps) {
  const q = useDisks()
  const all = q.data
  const found = all?.servers.flatMap((s) => s.disks.map((d) => ({ s, d }))).find(({ s, d }) => diskKey(s, d) === item)
  const name = all && found && diskName(found.d, found.s, isSeveral(all))
  useDiskHead(name)
  return (
    <Loaded q={q}>
      {() =>
        found && name !== undefined ? (
          <One key={item} s={found.s} d={found.d} name={name} now={now} reload={q.reload} />
        ) : (
          <GoneDisk />
        )
      }
    </Loaded>
  )
}
