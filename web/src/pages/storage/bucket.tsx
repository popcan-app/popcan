import { Tabs, TabsContent, TabsList, TabsTrigger } from "@popcan/ui"
import { useState } from "react"
import { bucketsChange, bucketsGet, bucketsRemove, type BucketDetail } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Ask } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Btn, FlipRow, Heads, Missing, Note, Row, Rows, Say, Sheet, Tile, Top, tried, useIcons } from "./bits"
import { Files, shutOf } from "./files"
import { appOf, filesText, holds, runs, warningText } from "./model"
import { MoveCard, MoveSteps } from "./move"
import { Old } from "./old"
import { useAll } from "./page"
import { bucketPath, storagePath, STORAGES, TABS, type BucketPart, type Tab } from "./paths"

const SLOW = 20_000
const FAST = 2_000
const MINUTE = 60_000

function headText(b: BucketDetail, now: number): string {
  const outside = b.kind === "outside"
  const values = {
    app: appOf(b),
    size: bytes(b.bytes),
    files: filesText(b.files),
    name: b.storageName,
  }
  if (b.gone)
    return t(outside ? "storage.bucket.goneOutside" : "storage.bucket.goneOwn", {
      ...values,
      when: saidWhen(b.gone, now),
    })
  return t(outside ? "storage.bucket.inOutside" : "storage.bucket.inOwn", values)
}

/** An old backup brought back the side these files had left: only the owner can say which one holds. */
function Waits({ b, reload }: { b: BucketDetail; reload: () => void }) {
  const [side, setSide] = useState<"new" | "old">()
  const values = { app: appOf(b), name: b.storageName }
  return (
    <Heads
      title={t("storage.bucket.waits")}
      end={
        <span className="flex min-w-0 flex-wrap gap-2 max-md:grid max-md:w-full">
          <Btn main onClick={() => setSide("new")}>
            {t("storage.bucket.waitsNew")}
          </Btn>
          <Btn onClick={() => setSide("old")}>{t("storage.bucket.waitsOld", values)}</Btn>
        </span>
      }
    >
      <p>{t("storage.bucket.waitsText", values)}</p>
      <Ask
        open={side !== undefined}
        onClose={() => setSide(undefined)}
        title={t(side === "old" ? "storage.bucket.waitsOldTitle" : "storage.bucket.waitsNewTitle", values)}
        description={t(side === "old" ? "storage.bucket.waitsOldText" : "storage.bucket.waitsNewText", values)}
        confirm={t("storage.bucket.waitsUse")}
        tone={side === "old" ? "danger" : "primary"}
        onConfirm={() => side && void tried(() => bucketsChange({ bucket: b.name }, { side }).finally(reload))}
      />
    </Heads>
  )
}

/** What the owner has to know before the files: what is wrong, whom it stops, and what can be done. */
function State({ b, onRemove, reload }: { b: BucketDetail; onRemove: () => void; reload: () => void }) {
  const now = useNow(MINUTE)
  const app = appOf(b)
  const name = b.storageName
  switch (b.state) {
    case "making":
      return (
        <Heads tone="off" title={t("storage.bucket.making")}>
          <p>{t("storage.bucket.makingText")}</p>
        </Heads>
      )
    case "waits":
      return <Waits b={b} reload={reload} />
    case "gone":
      return (
        <Heads
          tone="danger"
          title={t("storage.bucket.lost")}
          end={
            b.kind === "own" && (
              <Btn main to="/backups">
                {t("storage.bucket.lostGo")}
              </Btn>
            )
          }
        >
          <p>{t("storage.bucket.lostText", { app })}</p>
        </Heads>
      )
    case "away":
      if (b.move?.step === "open") return null
      return (
        <Heads
          tone="danger"
          title={t("storage.bucket.away", { name })}
          end={<Btn to={storagePath(b.storage)}>{t("storage.bucket.awayLook")}</Btn>}
        >
          <p>
            {b.measured > 0
              ? t("storage.bucket.awaySince", {
                  app,
                  when: saidWhen(b.measured, now),
                })
              : t("storage.bucket.awayText", { app })}
          </p>
        </Heads>
      )
    case "no-writes":
      return (
        <Heads tone="danger" title={t("storage.bucket.noWrites", { name })}>
          <p>{t("storage.bucket.noWritesText", { app })}</p>
        </Heads>
      )
    default:
  }
  if (b.gone)
    return (
      <Heads
        tone="off"
        title={t("storage.bucket.goneTitle")}
        end={b.removeable && <Btn onClick={onRemove}>{t("storage.bucket.remove")}</Btn>}
      >
        <p>
          {t("storage.bucket.goneText", { app })} {b.kind === "outside" && t("storage.bucket.gonePay", { name })}
        </p>
      </Heads>
    )
  if (b.putAway)
    return (
      <Heads tone="off" title={t("storage.bucket.putAway", { app })}>
        <p>{t("storage.bucket.putAwayText")}</p>
      </Heads>
    )
  if (!b.warning || holds(b.move)) return null
  const { title, text } = warningText(b.warning, name, b.kind)
  return (
    <Heads title={title}>
      <p>{text}</p>
    </Heads>
  )
}

function Access({ b, icon }: { b: BucketDetail; icon?: string }) {
  const now = useNow(MINUTE)
  const app = appOf(b)
  if (b.gone) return <Say>{t("storage.access.nobody")}</Say>
  return (
    <>
      <Rows label={t("storage.access.label")}>
        {b.access.map((a) => (
          <Row
            key={`${a.kind}:${a.name}`}
            media={a.kind === "app" ? <Tile name={a.name} src={icon} /> : undefined}
            title={a.name}
            text={`${t(a.write ? "storage.access.writes" : "storage.access.reads")} ${a.used > 0 ? t("storage.access.last", { when: saidWhen(a.used, now) }) : t("storage.access.never")}`}
          />
        ))}
        <Row title={t("storage.access.others")} text={t("storage.access.othersText")} />
      </Rows>
      {b.askedOpen && (
        <Heads title={t("storage.access.asked", { app })}>
          <p>{t("storage.access.askedText")}</p>
        </Heads>
      )}
      <Note>{t("storage.access.note", { app })}</Note>
    </>
  )
}

function Settings({ b, onRemove, reload }: { b: BucketDetail; onRemove: () => void; reload: () => void }) {
  const now = useNow(MINUTE)
  const [asks, setAsks] = useState(false)
  const { possible, on, last } = b.backup
  const change = (backup: boolean) => void tried(() => bucketsChange({ bucket: b.name }, { backup }).finally(reload))
  return (
    <Rows label={t("storage.bucket.settings")}>
      {possible ? (
        <FlipRow
          title={t("storage.set.backup")}
          text={
            on
              ? last > 0
                ? t("storage.set.backupLast", { when: saidWhen(last, now) })
                : t("storage.set.backupOn")
              : t("storage.set.backupOff")
          }
          on={on}
          onChange={(next) => (next ? change(true) : setAsks(true))}
        />
      ) : (
        <Row title={t("storage.set.backup")} text={t("storage.set.backupNone")} />
      )}
      <Row
        title={t("storage.set.remove")}
        text={
          b.removeable
            ? t("storage.set.removeAll", { count: b.files })
            : b.gone
              ? t("storage.set.removeMoves")
              : t("storage.set.removeUsed", { app: appOf(b) })
        }
        onOpen={b.removeable ? onRemove : undefined}
      />
      <Ask
        open={asks}
        onClose={() => setAsks(false)}
        title={t("storage.set.offTitle", { bucket: b.name })}
        description={t("storage.set.offText")}
        confirm={t("storage.set.offDo")}
        tone="danger"
        onConfirm={() => change(false)}
      />
    </Rows>
  )
}

const DOTS = {
  away: "error",
  gone: "error",
  "no-writes": "error",
  waits: "warn",
  making: "busy",
  works: undefined,
} as const

function Bucket({
  b,
  tab,
  folder,
  icon,
  reload,
}: {
  b: BucketDetail
  tab: Tab
  folder: string
  icon?: string
  reload: () => void
}) {
  const now = useNow(MINUTE)
  const [removing, setRemoving] = useState(false)
  const { name } = b
  const movable = !b.gone && !holds(b.move) && (b.state === "works" || b.state === "no-writes")
  return (
    <>
      <div className="flex min-w-0 flex-wrap items-start gap-x-6 gap-y-5">
        <div className="flex min-w-0 flex-[1_1_20rem] items-start gap-5 max-md:gap-3.5">
          <Tile name={appOf(b)} src={icon} faded={b.gone !== undefined} size="xl" />
          <div className="min-w-0 flex-1">
            <Top title={name} status={DOTS[b.state]}>
              <p>{headText(b, now)}</p>
            </Top>
          </div>
        </div>
        {movable && (
          <div className="max-md:grid max-md:w-full">
            <Btn to={bucketPath(name, "move")}>{t("storage.bucket.move")}</Btn>
          </div>
        )}
      </div>
      <State b={b} onRemove={() => setRemoving(true)} reload={reload} />
      <MoveCard b={b} reload={reload} />
      <Tabs
        value={tab}
        onValueChange={(next) =>
          navigate(
            bucketPath(
              name,
              TABS.find((x) => x === next),
            ),
            true,
          )
        }
        className="gap-6"
      >
        <TabsList
          aria-label={t("storage.bucket.label")}
          className="max-md:w-full max-md:[&>button]:min-h-10 max-md:[&>button]:flex-1"
        >
          {TABS.map((id) => (
            <TabsTrigger key={id} value={id}>
              {t(`storage.bucket.${id}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="files">{shutOf(b) ?? <Files key={folder} b={b} folder={folder} />}</TabsContent>
        <TabsContent value="access" className="grid gap-5">
          <Access b={b} icon={icon} />
        </TabsContent>
        <TabsContent value="settings">
          <Settings b={b} onRemove={() => setRemoving(true)} reload={reload} />
        </TabsContent>
      </Tabs>
      <Ask
        open={removing}
        onClose={() => setRemoving(false)}
        title={t("storage.set.removeTitle", { bucket: name })}
        description={t(b.backup.on ? "storage.set.removeBackup" : "storage.set.removeText", {
          files: filesText(b.files),
          size: bytes(b.bytes),
        })}
        confirm={t("storage.set.removeDo")}
        tone="danger"
        onConfirm={() => void tried(() => bucketsRemove({ bucket: name }).then(() => navigate(STORAGES, true)))}
      />
    </>
  )
}

const missing = (e: unknown) => e instanceof ApiError && e.status === 404

export function BucketPage({
  name,
  part,
  folder,
  to,
}: {
  name: string
  part: Exclude<BucketPart, "old">
  folder: string
  to?: string
}) {
  const [busy, setBusy] = useState(false)
  const q = useQuery(`bucket:${name}`, () => bucketsGet({ bucket: name }), busy ? FAST : SLOW)
  const iconOf = useIcons()
  const works = runs(q.data?.move) || q.data?.move?.oldRemoves === true || q.data?.state === "making"
  if (busy !== works) setBusy(works)
  const b = q.data
  const moves = part === "move" && !holds(b?.move)
  const tab = part === "move" ? "files" : part
  return (
    <Sheet
      pageKey={`bucket:${name}:${moves ? "move" : ""}`}
      title={name}
      back={moves ? bucketPath(name) : STORAGES}
      wide={!moves}
    >
      {!b && missing(q.error) ? (
        <Missing title={t("storage.bucket.gone")} text={t("storage.bucket.goneAway")} />
      ) : (
        <Loaded q={q}>
          {(d) =>
            moves ? (
              <MoveSteps b={d} icon={iconOf(d.app)} to={to} reload={q.reload} />
            ) : (
              <Bucket b={d} tab={tab} folder={folder} icon={iconOf(d.app)} reload={q.reload} />
            )
          }
        </Loaded>
      )}
    </Sheet>
  )
}

export function OldPage({ bucket, move }: { bucket: string; move?: string }) {
  const q = useAll()
  return (
    <Sheet pageKey={`bucket-old:${bucket}`} title={t("storage.old.page")} back={STORAGES}>
      <Loaded q={q}>{(all) => <Old bucket={bucket} move={move} all={all} reload={q.reload} />}</Loaded>
    </Sheet>
  )
}
