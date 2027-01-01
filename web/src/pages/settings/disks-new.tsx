import { Callout, Field, Input } from "@popcan/ui"
import { useState } from "react"
import {
  disksErase,
  disksGuest,
  disksGuestClose,
  disksUse,
  type DiskDrive,
  type DiskGuest,
  type DiskOrder,
  type DiskServer,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { Headline } from "../machines/bits"
import { listed } from "../machines/model"
import type { BodyProps } from "./body"
import {
  adviceOf,
  contentsName,
  diskPath,
  driveMarks,
  driveName,
  eraseInput,
  freeName,
  isGoing,
  isUsed,
  mayBeShared,
  mayErase,
  missed,
  orderFor,
  partsOf,
  placePath,
  popcanDisk,
  usedFor,
  type Use,
} from "./disks-model"
import { GoneDisk, useDiskHead } from "./disks-one"
import { DiskNameField, DriveFacts, Going, GuestNames, Missed, order, UseChoice, useDisks } from "./disks-parts"
import { Fold } from "./fold"
import { Act, Dlg, DlgActions, Group, Quiet } from "./quiet"

type Printed = DiskDrive & { print: string }

const SERIAL_TYPED = 4

/** The last question before a drive is erased. It names the drive and everything Popcan knows of what is on it. */
function EraseDialog({
  s,
  d,
  guest,
  wrong,
  onType,
  onClose,
  onDo,
}: {
  s: DiskServer
  d: Printed
  guest: DiskGuest | undefined
  /** What was typed does not fit this drive. */
  wrong: boolean
  onType: () => void
  onClose: () => void
  onDo: (typed: string) => Promise<unknown>
}) {
  const [typed, setTyped] = useState("")
  const [busy, setBusy] = useState(false)
  const { known, rest } = partsOf(d)
  const name = driveName(d)
  const more = guest ? guest.count - guest.folders.length : 0
  const dark = !guest && d.contents !== "unfinished"
  const ready = typed.trim().length >= (d.erase.by === "serial" ? SERIAL_TYPED : 1)
  return (
    <Dlg
      onClose={onClose}
      sticky
      title={t("disks.erase.title")}
      description={
        <>
          <bdi className="font-medium text-foreground">{name}</bdi>
          <span className="block">{driveMarks(d)}</span>
        </>
      }
      footer={
        <DlgActions
          onCancel={onClose}
          label={t("disks.erase.do", { name })}
          form="disk-erase"
          danger
          busy={busy}
          disabled={!ready}
        />
      }
    >
      {d.contents === "member" && <Callout tone="danger" title={t("disks.erase.member")} />}
      <div className="grid gap-2 text-sm">
        {known.length > 0 && (
          <p dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
            {t("disks.erase.on", { what: listed(known) })}
            {rest > 0 && ` · ${t("disks.contents.more", { count: rest })}`}
          </p>
        )}
        {guest && guest.folders.length > 0 && (
          <p dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
            {t("disks.erase.folders", { names: guest.folders.join(", ") })}
            {more > 0 && ` ${t("disks.guest.more", { count: more })}`}
          </p>
        )}
        {dark && <p>{t("disks.erase.unknown")}</p>}
        <p className="font-medium">{t("disks.erase.gone")}</p>
        {mayBeShared(d, s) && <p>{t("disks.erase.shared")}</p>}
      </div>
      <form
        id="disk-erase"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready || busy) return
          setBusy(true)
          void onDo(typed).then(() => setBusy(false))
        }}
      >
        <Field
          label={
            d.erase.by === "serial" ? t("disks.erase.serial") : t("disks.erase.size", { size: d.erase.size ?? "" })
          }
          error={wrong ? t("disks.error.typed") : undefined}
        >
          <Input
            name="typed"
            dir="ltr"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={32}
            className="max-md:min-h-11"
            value={typed}
            onChange={(e) => {
              setTyped(e.target.value)
              onType()
            }}
          />
        </Field>
      </form>
    </Dlg>
  )
}

/** What a new disk is for and its name, then the button that sets it up. */
function SetUp({
  s,
  d,
  guest,
  still,
  onDone,
  reload,
}: {
  s: DiskServer
  d: Printed
  guest: DiskGuest | undefined
  still: boolean
  onDone: (o: DiskOrder) => void
  reload: () => void
}) {
  const advice = adviceOf(d, s.disks)
  const [use, setUse] = useState<Use>(advice.use)
  const [own, setOwn] = useState<string>()
  const [asking, setAsking] = useState(false)
  const [wrong, setWrong] = useState(false)
  const [busy, setBusy] = useState(false)
  const name = own ?? freeName(use, s.disks)
  const asks = d.contents !== "empty"
  const erase = (typed: string) =>
    order(async () => {
      try {
        onDone(await disksErase(eraseInput(s, d, use, name, typed)))
        setAsking(false)
      } catch (e) {
        if (codeOf(e) !== "typed") throw e
        setWrong(true)
      }
    }, reload)
  return (
    <>
      <form
        className="grid min-w-0 gap-5 py-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (asks) {
            setWrong(false)
            setAsking(true)
            return
          }
          setBusy(true)
          void erase("").then(() => setBusy(false))
        }}
      >
        <UseChoice value={use} recommended={advice.given ? advice.use : undefined} onChange={setUse} />
        {advice.instead && <Quiet>{t("disks.form.replace", { name: advice.instead.name })}</Quiet>}
        {d.bus === "usb" && <Quiet>{t("disks.form.usb")}</Quiet>}
        <DiskNameField value={name} onChange={setOwn} />
        {!asks && mayBeShared(d, s) && <Quiet>{t("disks.erase.shared")}</Quiet>}
        <Act
          type="submit"
          variant={asks ? "ghost" : "neutral"}
          className="justify-self-start"
          loading={busy}
          disabled={!still || name.trim() === ""}
        >
          {t(asks ? "disks.form.erase" : "disks.form.do")}
        </Act>
      </form>
      {asking && (
        <EraseDialog
          s={s}
          d={d}
          guest={guest}
          wrong={wrong}
          onType={() => setWrong(false)}
          onClose={() => setAsking(false)}
          onDo={erase}
        />
      )}
    </>
  )
}

/** A disk another Popcan set up, or this one before it was forgotten. */
function TakeIn({
  s,
  disk,
  older,
  still,
  onDone,
  reload,
}: {
  s: DiskServer
  disk: string
  /** Root said that it has older files than last time. */
  older: boolean
  still: boolean
  onDone: (o: DiskOrder) => void
  reload: () => void
}) {
  const [use, setUse] = useState<Use>("none")
  const [own, setOwn] = useState<string>()
  const [busy, setBusy] = useState(false)
  const name = own ?? freeName(use, s.disks)
  return (
    <form
      className="grid min-w-0 gap-5 py-3"
      onSubmit={(e) => {
        e.preventDefault()
        setBusy(true)
        void order(
          async () =>
            onDone(
              await disksUse(
                { id: disk },
                {
                  ...(s.machine && { machine: s.machine }),
                  name: name.trim(),
                  ...usedFor(use),
                  ...(older && { accept: "older" as const }),
                },
              ),
            ),
          reload,
        ).then(() => setBusy(false))
      }}
    >
      {older && <Quiet>{t("disks.older.text")}</Quiet>}
      <UseChoice value={use} onChange={setUse} />
      <DiskNameField value={name} onChange={setOwn} />
      <Act
        type="submit"
        variant="neutral"
        className="justify-self-start"
        loading={busy}
        disabled={!still || name.trim() === ""}
      >
        {t(older ? "disks.older.do" : "disks.offer.use")}
      </Act>
    </form>
  )
}

function offerOf(d: DiskDrive, seen: boolean): { title: string; text: string } {
  const { refused } = d.erase
  const key =
    isUsed(d) || d.contents === "system" || d.contents === "other"
      ? "used"
      : refused === "listed" || refused === "double"
        ? refused
        : d.contents
  return {
    title: t(`disks.offer.${key}.title`),
    text: t(key === "files" && seen ? "disks.offer.files.seen" : `disks.offer.${key}.text`),
  }
}

function Ready({ s, o }: { s: DiskServer; o: DiskOrder }) {
  const disk = s.disks.find((x) => x.id === o.disk)
  const name = disk?.name ?? o.name ?? ""
  const backups = disk?.usedFor === "backups" && s.main
  return (
    <Headline
      status="ok"
      title={t("disks.done.title", { name })}
      text={t(backups ? "disks.done.backups" : "disks.done.text")}
    >
      {backups && (
        <Act variant="neutral" onClick={() => navigate(placePath(disk.id))}>
          {t("disks.done.toBackups")}
        </Act>
      )}
      {disk && <Act onClick={() => navigate(diskPath(disk.id))}>{t("disks.done.open")}</Act>}
    </Headline>
  )
}

const RECOVERS: ReadonlySet<DiskDrive["contents"]> = new Set(["files", "popcan"])

function Offer({
  s,
  d,
  o,
  now,
  onOrder,
  reload,
}: {
  s: DiskServer
  d: Printed
  o: DiskOrder | undefined
  now: number
  onOrder: (o: DiskOrder) => void
  reload: () => void
}) {
  const [busy, setBusy] = useState(false)
  const which = s.machine ? { machine: s.machine } : {}
  const works = s.state === "works"
  const still = works && !busy && !isGoing(s.order)
  const guest = s.guest?.print === d.print ? s.guest : undefined
  const run = (what: () => Promise<DiskOrder>) => {
    setBusy(true)
    void order(async () => onOrder(await what()), reload).then(() => setBusy(false))
  }
  const said = offerOf(d, guest !== undefined)
  const disk = popcanDisk(d)
  const free = d.erase.refused === undefined && !isUsed(d)
  const erasable = mayErase(d, s, o)
  const { known, rest } = partsOf(d)
  const form = <SetUp s={s} d={d} guest={guest} still={still} onDone={onOrder} reload={reload} />
  const first = d.contents === "empty" || d.contents === "unfinished"
  return (
    <>
      {isGoing(o) ? (
        <Going o={o} />
      ) : (
        <Headline
          status={d.contents === "member" || d.erase.refused === "double" ? "warn" : "off"}
          title={said.title}
          text={works ? said.text : t("disks.offer.away.text")}
        >
          {!isUsed(d) && RECOVERS.has(d.contents) && !guest && (
            <Act
              variant={disk ? "ghost" : "neutral"}
              disabled={!still}
              onClick={() => run(() => disksGuest({ ...which, print: d.print }))}
            >
              {t("disks.guest.see")}
            </Act>
          )}
        </Headline>
      )}
      <Missed of={missed(o, now)} />
      <Group title={t("disks.on.title")}>
        <div className="grid gap-1 py-3 text-sm">
          {known.length === 0 && <p>{contentsName(d)}</p>}
          {known.map((text) => (
            <p key={text} dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
              {text}
            </p>
          ))}
          {known.length > 0 && rest > 0 && (
            <p className="text-muted-foreground">{t("disks.contents.more", { count: rest })}</p>
          )}
        </div>
      </Group>
      {guest && (
        <>
          <GuestNames guest={guest} />
          <div className="grid justify-items-start gap-3">
            <Quiet>{t("disks.guest.open")}</Quiet>
            <Act disabled={!still} onClick={() => run(() => disksGuestClose(which))}>
              {t("disks.guest.close")}
            </Act>
          </div>
        </>
      )}
      {disk && !isUsed(d) && d.erase.refused !== "listed" && (
        <Group title={t("disks.offer.use")}>
          <TakeIn
            s={s}
            disk={disk}
            older={o?.do === "use" && o.code === "older"}
            still={still}
            onDone={onOrder}
            reload={reload}
          />
        </Group>
      )}
      {first && erasable && <Group title={t("disks.new.see")}>{form}</Group>}
      <div className="grid divide-y divide-border border-y border-border">
        {!first && free && (
          <Fold title={t("disks.offer.erase")}>
            {erasable ? form : <div className="py-3 text-sm text-muted-foreground">{t("disks.offer.looked")}</div>}
          </Fold>
        )}
        <DriveFacts d={d} type={partTypes(d)} />
      </div>
    </>
  )
}

const partTypes = (d: DiskDrive) => listed([...new Set(d.parts.map((p) => p.type).filter(Boolean))])

function Drive({ item, now }: { item: string; now: number }) {
  const q = useDisks()
  const [mine, setMine] = useState<number>()
  const servers = q.data?.servers ?? []
  const at = servers.find((s) => s.new.some((d) => d.print === item))
  const about = at ?? servers.find((s) => orderFor(s, item, mine))
  const o = about && orderFor(about, item, mine)
  const ready = o?.code === "ok" && (o.do === "erase" || o.do === "use") ? o : undefined
  const d = at?.new.find((x): x is Printed => x.print === item)
  useDiskHead(d ? driveName(d) : o?.drive ? driveName(o.drive) : t("settings.map.drive.label"))
  const give = (next: DiskOrder) => setMine(next.number)
  return (
    <Loaded q={q}>
      {() =>
        ready && about ? (
          <Ready s={about} o={ready} />
        ) : at && d ? (
          <Offer s={at} d={d} o={o} now={now} onOrder={give} reload={q.reload} />
        ) : isGoing(o) ? (
          <Going o={o} />
        ) : (
          <>
            <Missed of={missed(o, now)} />
            <GoneDisk />
          </>
        )
      }
    </Loaded>
  )
}

export const NewDrive = ({ item = "", now }: BodyProps) => <Drive key={item} item={item} now={now} />
