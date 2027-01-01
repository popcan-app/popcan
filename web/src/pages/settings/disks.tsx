import { useState } from "react"
import { disksLook, type Disk, type DiskDrive, type DiskList, type DiskServer } from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { Headline, Mark } from "../machines/bits"
import type { BodyProps } from "./body"
import {
  contentsName,
  diskKey,
  diskName,
  diskPath,
  diskSaid,
  diskSize,
  driveKind,
  driveMarks,
  driveName,
  drivePath,
  headOf,
  isGoing,
  isOffer,
  isOnly,
  isSeveral,
  missed,
  namesOn,
  oneText,
  serverSaid,
} from "./disks-model"
import { History, Missed, order, useDisks } from "./disks-parts"
import { Fold } from "./fold"
import { Act, Group, OpenRow, Quiet, Row } from "./quiet"
import { saidWhen } from "./said"

function DiskRow({ s, d, several }: { s: DiskServer; d: Disk; several: boolean }) {
  const name = diskName(d, s, several)
  const { status, mark } = diskSaid(d, name)
  const working = d.work && d.state === "here" && status === "ok"
  const [drive] = d.drives
  return (
    <OpenRow
      label={<bdi>{name}</bdi>}
      hint={[
        [
          drive && driveKind(drive),
          diskSize(drive?.size ?? d.size),
          d.free >= 0 && t("disks.free", { size: diskSize(d.free) }),
        ]
          .filter(Boolean)
          .join(" · "),
        namesOn(d),
      ]
        .filter(Boolean)
        .map((line) => (
          <span key={line} dir="auto" className="block">
            {line}
          </span>
        ))}
      value={working ? <Mark status="busy">{t("disks.state.working")}</Mark> : <Mark status={status}>{mark}</Mark>}
      href={diskPath(diskKey(s, d))}
    />
  )
}

function NewRow({ d }: { d: DiskDrive }) {
  const href = drivePath(d)
  const label = <bdi>{driveName(d)}</bdi>
  const hint = [contentsName(d), driveMarks(d)].join(" · ")
  return isOffer(d) && href ? (
    <OpenRow label={label} hint={hint} value={t("disks.state.new")} href={href} />
  ) : (
    <Row label={label} hint={hint} />
  )
}

function Looked({ s, reload, now }: { s: DiskServer; reload: () => void; now: number }) {
  const [busy, setBusy] = useState(false)
  const going = isGoing(s.order)
  const look = () => {
    setBusy(true)
    void order(() => disksLook(s.machine ? { machine: s.machine } : {}), reload).then(() => setBusy(false))
  }
  return (
    <Row
      label={t("disks.looked.label")}
      hint={
        going && s.order?.do === "look"
          ? t("disks.looked.running")
          : `${s.at > 0 ? saidWhen(s.at, now) : t("disks.looked.never")}. ${t("disks.looked.hint")}`
      }
    >
      <Act loading={busy || (going && s.order?.do === "look")} disabled={going} onClick={look}>
        {t("disks.looked.again")}
      </Act>
    </Row>
  )
}

function Server({ s, several, now, reload }: { s: DiskServer; several: boolean; now: number; reload: () => void }) {
  const works = s.state === "works"
  const title = several ? s.name || t("disks.title") : t("disks.title")
  const text = several && !works ? serverSaid(s, now) : undefined
  return (
    <>
      <Group title={title} description={text && `${text.title}. ${text.text}`}>
        {s.disks.map((d) => (
          <DiskRow key={diskKey(s, d)} s={s} d={d} several={false} />
        ))}
        {works && <Looked s={s} now={now} reload={reload} />}
      </Group>
      {works && s.new.length > 0 && (
        <Group title={t("disks.new.list")}>
          {s.new.map((d, i) => (
            <NewRow key={d.print ?? i} d={d} />
          ))}
        </Group>
      )}
    </>
  )
}

const KNOW = ["dead", "house", "stolen"] as const

function All({ all, now, reload }: { all: DiskList; now: number; reload: () => void }) {
  const head = headOf(all, now)
  const several = isSeveral(all)
  const only = isOnly(all)
  const [first] = all.servers
  const looks = all.servers.flatMap((s) => (s.order?.do === "look" ? [missed(s.order, now)] : [])).find(Boolean)
  return (
    <>
      {head && (
        <Headline status={head.status} title={head.title} text={head.text}>
          {head.to && head.do && (
            <Act variant="neutral" onClick={() => navigate(head.to!)}>
              {t(head.do)}
            </Act>
          )}
        </Headline>
      )}
      <Missed of={looks} />
      {only && first && head?.status !== "ok" && first.state === "works" && <Quiet>{oneText(first)}</Quiet>}
      {all.servers.map((s) => (
        <Server key={s.machine} s={s} several={several} now={now} reload={reload} />
      ))}
      <div className="grid divide-y divide-border border-y border-border">
        {!only && (
          <Fold title={t("disks.know.title")}>
            {KNOW.map((k) => (
              <Row key={k} label={t(`disks.know.${k}`)} hint={t(`disks.know.${k}Text`)} />
            ))}
          </Fold>
        )}
        <History now={now} />
      </div>
    </>
  )
}

export function Disks({ now }: BodyProps) {
  const q = useDisks()
  return <Loaded q={q}>{(all) => <All all={all} now={now} reload={q.reload} />}</Loaded>
}
