import { cn, Meter, StatusDot, Tag } from "@popcan/ui"
import { ChevronRight, Cloud, HardDrive } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  bucketsList,
  storagesList,
  type BucketCard,
  type StorageCard,
  type StorageOldFiles,
  type StoragesPage,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { followLink } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery, type Query } from "../../lib/use-query"
import { saidWhen } from "../settings/said"
import { Btn, Heads, Note, Part, Row, Rows, Sheet, Tile, Top, useIcons } from "./bits"
import {
  appOf,
  bucketState,
  bucketText,
  figuresOf,
  headOf,
  isShifting,
  listed,
  nextOf,
  runs,
  stateOf,
  whereText,
} from "./model"
import { ADD, addPath, bucketPath, storagePath, STORAGES } from "./paths"

const SLOW = 30_000
const FAST = 3_000
const MINUTE = 60_000

export interface All {
  page: StoragesPage
  buckets: BucketCard[]
}

const working = (all: All | undefined) =>
  all !== undefined &&
  (all.page.storages.some((s) => s.state === "making" || isShifting(s)) || all.buckets.some((b) => runs(b.move)))

/** The storages and their buckets, asked again sooner while something is at work. */
export function useAll(): Query<All> {
  const [busy, setBusy] = useState(false)
  const q = useQuery<All>(
    "storage",
    async () => {
      const [page, buckets] = await Promise.all([storagesList(), bucketsList()])
      return { page, buckets }
    },
    busy ? FAST : SLOW,
  )
  if (busy !== working(q.data)) setBusy(!busy)
  return q
}

function Card({ s, page, now }: { s: StorageCard; page: StoragesPage; now: number }) {
  const { figure, under } = figuresOf(s, now)
  const state = stateOf(s, now, nextOf(s, page.storages))
  const tone = s.state === "no-writes" ? "danger" : s.state === "nearly-full" ? "warn" : undefined
  return (
    <li className="min-w-0">
      <a
        href={storagePath(s.id)}
        onClick={followLink}
        className="group squircle flex h-full w-full min-w-0 flex-col rounded-3xl bg-surface-2 p-5 text-start hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
      >
        <span className="flex w-full min-w-0 items-center gap-2">
          <span dir="auto" className="min-w-0 text-title font-medium [overflow-wrap:anywhere]">
            {s.name}
          </span>
          {s.usual && <Tag tone="outline">{t("storage.card.usual")}</Tag>}
          <ChevronRight
            aria-hidden
            className="ms-auto size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none rtl:-scale-x-100"
          />
        </span>
        <span className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {whereText(s, page.providers, page.disks !== undefined)}
        </span>
        {s.state !== "making" && (
          <>
            <span className="mt-7 text-2xl font-medium tracking-tight tabular-nums max-md:mt-4">{figure}</span>
            <span className="mt-1 text-sm text-pretty text-muted-foreground tabular-nums">{under}</span>
            {s.total > 0 && s.state !== "disk-away" && (
              <Meter
                value={s.used}
                max={s.total}
                label={`${s.name}, ${under}`}
                tone={tone}
                className="mt-3 bg-foreground/12"
              />
            )}
          </>
        )}
        {s.backup !== undefined && (
          <span className="mt-3 text-sm text-pretty text-muted-foreground tabular-nums">
            {t("storage.card.backup", { when: saidWhen(s.backup, now) })}
          </span>
        )}
        <span
          className={cn(
            "mt-auto flex items-baseline gap-2 pt-4 text-sm",
            state.status === "ok" && "text-muted-foreground",
          )}
        >
          <StatusDot status={state.status} label={null} className="animate-none" />
          {state.text}
        </span>
      </a>
    </li>
  )
}

export function BucketRow({ b, icon, short }: { b: BucketCard; icon?: string; short?: boolean }) {
  const state = bucketState(b)
  return (
    <Row
      media={<Tile name={appOf(b)} src={icon} faded={b.gone !== undefined} />}
      title={b.name}
      text={bucketText(b)}
      state={state?.text ?? (short ? undefined : b.storageName)}
      mark={state?.status}
      href={bucketPath(b.name)}
    />
  )
}

function OldRow({ o, of, icon, now }: { o: StorageOldFiles; of: BucketCard | undefined; icon?: string; now: number }) {
  const back = o.until > 0
  const values = { when: saidWhen(o.since, now), size: bytes(o.bytes) }
  return (
    <Row
      media={<Tile name={of ? appOf(of) : o.bucket} src={icon} faded />}
      title={t("storage.row.old", { bucket: o.bucket })}
      text={t(o.lossy ? "storage.row.oldLossy" : back ? "storage.row.oldBack" : "storage.row.oldText", values)}
      state={o.storageName}
      href={back ? bucketPath(o.bucket) : bucketPath(o.bucket, "old", { move: o.move })}
    />
  )
}

function Way({
  href,
  icon,
  name,
  text,
  foot,
}: {
  href: string
  icon: ReactNode
  name: string
  text: string
  foot: string
}) {
  return (
    <a
      href={href}
      onClick={followLink}
      className="squircle grid min-w-0 content-start gap-1.5 rounded-3xl bg-surface-2 p-6 text-start hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring max-md:p-5"
    >
      <span aria-hidden className="mb-5 max-md:mb-2 [&_svg]:size-7">
        {icon}
      </span>
      <span className="text-title font-medium">{name}</span>
      <span className="text-base text-pretty text-muted-foreground">{text}</span>
      <span className="mt-2 text-sm text-pretty text-muted-foreground">{foot}</span>
    </a>
  )
}

/** The two kinds of storage to choose from. */
export const Ways = ({ page }: { page: StoragesPage }) => (
  <div role="group" aria-label={t("storage.add.ways")} className="grid min-w-0 grid-cols-2 gap-3 max-md:grid-cols-1">
    <Way
      href={addPath("own")}
      icon={<HardDrive />}
      name={t("storage.add.own")}
      text={t("storage.add.ownText")}
      foot={page.disks ? t("storage.add.ownDisks") : t("storage.add.ownFree", { size: bytes(page.freeHere) })}
    />
    <Way
      href={addPath("outside")}
      icon={<Cloud />}
      name={t("storage.add.outside")}
      text={t("storage.add.outsideText")}
      foot={t("storage.add.outsideFoot")}
    />
  </div>
)

function First({ page }: { page: StoragesPage }) {
  return (
    <>
      <Top title={t("storage.head.none")}>
        <p>{t("storage.head.noneText")}</p>
      </Top>
      <Ways page={page} />
      <Note>
        {t("storage.page.noNeed")} {t("storage.page.s3")}
      </Note>
    </>
  )
}

/** What makes room again, on the page while a storage of the owner is full. */
function Room({ page }: { page: StoragesPage }) {
  const { room, storages } = page
  const stuck = storages.filter((s) => s.state === "no-writes").flatMap((s) => s.affected.map((a) => a.title || a.app))
  const go = room && (
    <Btn main to={bucketPath(room.bucket, "move", { to: room.to })}>
      {t("storage.page.roomGo")}
    </Btn>
  )
  if (stuck.length > 0)
    return (
      <Heads tone="danger" title={t("storage.page.cannotSave", { apps: listed(stuck) })} end={go}>
        <p>{t("storage.page.cannotSaveText", { count: stuck.length })}</p>
      </Heads>
    )
  if (!room) return null
  return (
    <Heads title={t("storage.page.room")} end={go}>
      <p>{t("storage.page.roomText", { bucket: room.bucket, size: bytes(room.frees) })}</p>
    </Heads>
  )
}

function Storages({ all: { page, buckets } }: { all: All }) {
  const now = useNow(MINUTE)
  const iconOf = useIcons()
  const head = headOf(page, buckets)
  return (
    <>
      <Top title={head.title} status={head.status}>
        <p role="status">{head.text}</p>
      </Top>
      <Room page={page} />
      <Part
        title={t("storage.page.storages")}
        end={
          <Btn small to={ADD}>
            {t("storage.page.add")}
          </Btn>
        }
      >
        <ul
          aria-label={t("storage.page.storages")}
          className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(15.5rem,1fr))] gap-3 max-md:grid-cols-1"
        >
          {page.storages.map((s) => (
            <Card key={s.id} s={s} page={page} now={now} />
          ))}
        </ul>
      </Part>
      <Part title={t("storage.page.buckets")} hint={t("storage.page.bucketsHint")}>
        {buckets.length + page.old.length > 0 ? (
          <Rows label={t("storage.page.buckets")}>
            {page.old.map((o) => {
              const of = buckets.find((b) => b.name === o.bucket)
              return <OldRow key={o.move} o={o} of={of} icon={iconOf(of?.app)} now={now} />
            })}
            {buckets.map((b) => (
              <BucketRow key={b.name} b={b} icon={iconOf(b.app)} />
            ))}
          </Rows>
        ) : (
          <p className="text-base text-pretty text-muted-foreground">{t("storage.page.noBuckets")}</p>
        )}
      </Part>
      <Note>{t("storage.page.s3")}</Note>
    </>
  )
}

export function MainPage() {
  const q = useAll()
  const none = q.data?.page.storages.length === 0 && q.data.buckets.length === 0
  return (
    <Sheet pageKey="storage" wide={!none}>
      <Loaded q={q}>{(all) => (none ? <First page={all.page} /> : <Storages all={all} />)}</Loaded>
    </Sheet>
  )
}

export function AddPage() {
  const q = useQuery("storages", () => storagesList())
  return (
    <Sheet pageKey="storage-add" title={t("storage.page.add")} back={STORAGES}>
      <Top title={t("storage.add.title")}>
        <p>{t("storage.add.text")}</p>
      </Top>
      <Loaded q={q}>{(page) => <Ways page={page} />}</Loaded>
    </Sheet>
  )
}
