import { Callout, Field, Input, RadioGroup, RadioGroupItem, StatusLabel } from "@popcan/ui"
import { useState } from "react"
import {
  disksList,
  disksOrders,
  type DiskDrive,
  type DiskGuest,
  type DiskList,
  type DiskOrder,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Headline } from "../machines/bits"
import { said } from "../machines/model"
import { DISK_ERRORS, diskSize, driveKind, driveModel, driveName, isLively, shortHead, type Use } from "./disks-model"
import { Fold } from "./fold"
import { Group, NoRows, Row } from "./quiet"
import { saidWhen } from "./said"

const SLOW = 10_000
const FAST = 1_500

/** The disks of every server. While one is at work it is asked often. */
export function useDisks() {
  const [busy, setBusy] = useState(false)
  const q = useQuery("disks", () => disksList(), busy ? FAST : SLOW)
  const lively = isLively(q.data)
  if (lively !== busy) setBusy(lively)
  return q
}

export function DisksMark({ all, now }: { all: DiskList; now: number }) {
  const head = shortHead(all, now)
  return head ? <StatusLabel status={head.status}>{head.title}</StatusLabel> : null
}

/** Runs one order and reads the list again, also when the owner had to sign in anew in between. */
export function order(run: () => Promise<unknown>, reload: () => void): Promise<boolean> {
  return attempt(async () => {
    try {
      await said(run, DISK_ERRORS)
    } finally {
      reload()
    }
  })
}

export const Going = ({ o }: { o: DiskOrder }) => (
  <Headline status="busy" title={t(`disks.doing.${o.do}.title`)} text={t(`disks.doing.${o.do}.text`)} />
)

export const Missed = ({ of }: { of: { title: string; text: string } | undefined }) =>
  of ? (
    <Callout tone="warn" role="status" title={of.title}>
      {of.text}
    </Callout>
  ) : null

/** The names at the top of a drive that is open to look at. They are words of whoever used it before. */
export function GuestNames({ guest: g }: { guest: DiskGuest }) {
  const more = g.count - g.folders.length
  return (
    <Group
      title={t("disks.guest.title")}
      description={t("disks.guest.used", { used: diskSize(g.used), total: diskSize(g.size) })}
    >
      {g.folders.length === 0 ? (
        <NoRows>{t("disks.guest.none")}</NoRows>
      ) : (
        <ul className="grid min-w-0 gap-x-6 gap-y-1.5 py-3 text-sm sm:grid-cols-2">
          {g.folders.map((name) => (
            <li key={name} dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
              {name}
            </li>
          ))}
          {more > 0 && <li className="text-muted-foreground">{t("disks.guest.more", { count: more })}</li>}
        </ul>
      )}
    </Group>
  )
}

export function DriveFacts({ d, type }: { d: DiskDrive; type?: string }) {
  const model = driveModel(d)
  return (
    <Fold title={t("disks.facts.title")}>
      {model && <Row label={t("disks.facts.model")} value={<bdi>{model}</bdi>} />}
      <Row label={t("disks.facts.kind")} value={driveKind(d)} />
      <Row label={t("disks.facts.size")} value={diskSize(d.size)} />
      <Row
        label={t("disks.facts.serial")}
        value={d.serial ? <bdi dir="ltr">{d.serial}</bdi> : t("disks.facts.noSerial")}
      />
      <Row label={t("disks.facts.bus")} value={t(`disks.drive.bus.${d.bus}`)} />
      {type && <Row label={t("disks.facts.type")} value={<bdi dir="ltr">{type}</bdi>} />}
    </Fold>
  )
}

const USES = ["backups", "large", "none"] as const satisfies readonly Use[]

export function UseChoice({
  value,
  recommended,
  onChange,
}: {
  value: Use
  recommended?: Use
  onChange: (use: Use) => void
}) {
  return (
    <Field label={t("disks.form.title")}>
      <RadioGroup value={value} onValueChange={(v) => onChange(v as Use)}>
        {USES.map((u) => {
          const what = t(`disks.for.${u}`)
          return (
            <RadioGroupItem
              key={u}
              value={u}
              label={u === recommended ? t("disks.form.recommended", { what }) : what}
              description={t(`disks.for.${u}Text`)}
            />
          )
        })}
      </RadioGroup>
    </Field>
  )
}

export const NAME_MAX = 60

export const DiskNameField = ({ value, onChange }: { value: string; onChange: (name: string) => void }) => (
  <Field label={t("disks.name.label")} description={t("disks.name.hint")}>
    <Input
      name="name"
      dir="auto"
      autoComplete="off"
      spellCheck={false}
      maxLength={NAME_MAX}
      className="max-md:min-h-11"
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  </Field>
)

function Orders({ disk, now }: { disk?: string; now: number }) {
  const q = useQuery(`disks-orders:${disk ?? ""}`, () => disksOrders(disk ? { disk } : {}))
  return (
    <Loaded q={q}>
      {(all) =>
        all.length === 0 ? (
          <NoRows>{t("disks.history.none")}</NoRows>
        ) : (
          all.map((o) => {
            const what = t(`disks.history.${o.do}`)
            const name = o.name || (o.drive && driveName(o.drive))
            return (
              <Row
                key={`${o.machine}:${o.number}`}
                label={disk === undefined && name ? t("disks.history.with", { what, name }) : what}
                hint={saidWhen(o.at, now)}
                value={t(!o.code ? "disks.history.going" : o.code === "ok" ? "disks.history.ok" : "disks.history.not")}
              />
            )
          })
        )
      }
    </Loaded>
  )
}

export const History = (props: { disk?: string; now: number }) => (
  <Fold title={t(props.disk ? "disks.history.title" : "disks.history.all")}>
    <Orders {...props} />
  </Fold>
)
