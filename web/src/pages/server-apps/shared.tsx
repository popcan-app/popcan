import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import {
  backupsPlacesList,
  serverSharedCopy,
  serverSharedDelete,
  serverSharedList,
  serverSharedPlan,
  serverSharedRestore,
  type ServerAppCopy,
  type ServerAppDetail,
  type ServerShared,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { useServerEvents } from "../../lib/widget-events"
import { PRESET } from "../backups/words"
import { Act, Ask, Dlg, DlgActions, Group, OpenRow, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { JOBS_EVENTS_PATH, Lead, Notice, tried } from "./bits"
import { CopyRow, onItsWay, PlanDialog } from "./copies"
import { Read } from "./failed"
import { sharedText } from "./model"
import { SHARED_PATH } from "./paths"

const SLOW = 60_000
const FAST = 2_000
const HOW = [
  ["beside", "serverapps.shared.beside", "serverapps.shared.besideHint"],
  ["over", "serverapps.shared.over", "serverapps.shared.overHint"],
] as const
type How = (typeof HOW)[number][0]

const useShared = (every = SLOW) => {
  const q = useQuery("server-shared", () => serverSharedList(), every)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  return q
}

const Sizes = ({ s }: { s: ServerShared }) => (
  <Group>
    <Row label={t("serverapps.shared.size")} value={s.size > 0 ? bytes(s.size) : t("serverapps.shared.unknown")} />
    {s.free > 0 && <Row label={t("serverapps.shared.free")} value={bytes(s.free)} />}
  </Group>
)

function Turn({ s, onSaved, onClose }: { s: ServerShared; onSaved: () => void; onClose: () => void }) {
  const places = useQuery("backups-places", () => backupsPlacesList()).data?.items ?? []
  const off = s.plan.preset === "off"
  return (
    <PlanDialog
      title={t("serverapps.shared.turnOn")}
      plan={off ? { ...s.plan, preset: "light" } : s.plan}
      offText={t("serverapps.shared.planOff")}
      places={places}
      save={(plan) => serverSharedPlan({ ...plan, machine: s.machine })}
      onSaved={onSaved}
      onClose={onClose}
    >
      <Sizes s={s} />
      {s.free > 0 && s.size > s.free && <p className="text-sm">{t("serverapps.shared.noRoom")}</p>}
    </PlanDialog>
  )
}

/** Offers to back up the shared folders while the files an app keeps there are in no copy. */
export function SharedOffer({ detail }: { detail: Pick<ServerAppDetail, "shared" | "machine"> }) {
  const q = useShared()
  const [asking, setAsking] = useState(false)
  const s = q.data?.find((x) => x.machine === (detail.machine ?? ""))
  if (detail.shared.length === 0 || !s || s.plan.preset !== "off") return null
  return (
    <Notice
      title={t("serverapps.shared.offerTitle")}
      end={
        <Act variant="neutral" onClick={() => setAsking(true)}>
          {t("serverapps.shared.turnOn")}
        </Act>
      }
    >
      {s.size > 0 && s.free > 0
        ? t("serverapps.shared.offerText", { size: bytes(s.size), free: bytes(s.free) })
        : t("serverapps.shared.offerUnknown")}
      {asking && <Turn s={s} onSaved={q.reload} onClose={() => setAsking(false)} />}
    </Notice>
  )
}

/** Where files of an app lie that its own copies do not have, and whether they are copied. */
export function SharedRow({ detail }: { detail: ServerAppDetail }) {
  const s = useShared().data?.find((x) => x.machine === (detail.machine ?? ""))
  return (
    <OpenRow
      label={sharedText(detail.shared)}
      hint={t(s && s.plan.preset !== "off" ? "serverapps.shared.copied" : "serverapps.shared.noCopy")}
      value={detail.sharedDisk > 0 ? bytes(detail.sharedDisk) : undefined}
      href={SHARED_PATH}
    />
  )
}

function Restore({
  s,
  copy,
  onDone,
  onClose,
}: {
  s: ServerShared
  copy: ServerAppCopy
  onDone: () => void
  onClose: () => void
}) {
  const [how, setHow] = useState<How>()
  const [busy, setBusy] = useState(false)
  const now = useNow(SLOW)
  const restore = () => {
    if (!how) return
    setBusy(true)
    void tried(() =>
      serverSharedRestore({ copy: copy.id, from: s.machine, to: s.gone ? "" : s.machine, how }).finally(onDone),
    ).then(onClose)
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.copies.restoreTitle")}
      description={t("serverapps.shared.restoreText", { when: saidWhen(copy.created, now) })}
      footer={
        <DlgActions
          danger={how === "over"}
          onCancel={onClose}
          onDo={restore}
          busy={busy}
          disabled={!how}
          label={t("serverapps.copies.restore")}
        />
      }
    >
      <RadioGroup
        variant="row"
        aria-label={t("serverapps.copies.restoreTitle")}
        value={how ?? ""}
        onValueChange={(v) => setHow(HOW.find(([id]) => id === v)?.[0])}
      >
        {HOW.map(([id, label, hint]) => (
          <RadioGroupItem key={id} value={id} label={t(label)} description={t(hint)} />
        ))}
      </RadioGroup>
    </Dlg>
  )
}

const CODES = ["disk", "away", "host", "refuses"] as const

function Last({ s }: { s: ServerShared }) {
  const { job } = s
  if (!job) return null
  if (job.status === "failed") {
    const why = CODES.find((c) => c === job.code) ?? job.kind
    return <Notice title={t(`serverapps.shared.fails.${why}`)} />
  }
  if (job.kind !== "restore") return null
  if (job.status === "running") return <Notice title={t("serverapps.shared.restoring")} />
  return (
    <Notice title={t("serverapps.shared.restored")}>
      {job.into !== "." && t("serverapps.shared.into", { folder: job.into })}
    </Notice>
  )
}

type Asked = { kind: "plan" } | { kind: "restore" | "delete"; copy: ServerAppCopy }

function One({ s, several, reload }: { s: ServerShared; several: boolean; reload: () => void }) {
  const now = useNow(SLOW)
  const [asked, setAsked] = useState<Asked>()
  const places = useQuery("backups-places", () => backupsPlacesList()).data?.items ?? []
  const close = () => setAsked(undefined)
  const busy = s.job?.status === "running"
  const last = s.copies.find((c) => c.status === "done")
  const off = s.plan.preset === "off"
  return (
    <>
      <Lead
        title={several ? <bdi>{s.name || t("machines.unnamed")}</bdi> : t("serverapps.shared.title")}
        end={
          !s.gone && (
            <Act
              variant="neutral"
              disabled={busy || s.problem !== undefined}
              onClick={() => void tried(() => serverSharedCopy({ machine: s.machine }).finally(reload))}
            >
              {t("serverapps.copies.make")}
            </Act>
          )
        }
      >
        <p>{t(s.gone ? "serverapps.shared.gone" : "serverapps.shared.about")}</p>
        <p>{last ? t("serverapps.copies.last", { when: saidWhen(last.created, now) }) : t("serverapps.copies.none")}</p>
        {last && last.waiting.length > 0 && <p>{onItsWay(last, places)}</p>}
      </Lead>
      {s.problem && (
        <Notice
          title={t("serverapps.copies.problem.title")}
          end={<Act onClick={() => navigate("/backups")}>{t("serverapps.copies.toBackups")}</Act>}
        >
          {t(`serverapps.copies.problem.${s.problem}`)}
        </Notice>
      )}
      <Last s={s} />
      {!s.gone && (
        <>
          <Sizes s={s} />
          <Group>
            <Row
              label={t("serverapps.shared.turnOn")}
              hint={off ? t("serverapps.shared.planOff") : t(`serverapps.copies.plan.${s.plan.preset}`)}
              value={t(PRESET[s.plan.preset].name)}
            >
              <Act onClick={() => setAsked({ kind: "plan" })}>{t("serverapps.area.change")}</Act>
            </Row>
          </Group>
        </>
      )}
      {s.copies.length > 0 && (
        <Group title={t("serverapps.copies.list")}>
          {s.copies.map((c) => (
            <CopyRow
              key={c.id}
              copy={c}
              places={places}
              now={now}
              busy={busy}
              onRestore={() => setAsked({ kind: "restore", copy: c })}
              onDelete={() => setAsked({ kind: "delete", copy: c })}
            />
          ))}
        </Group>
      )}
      {asked?.kind === "plan" && <Turn s={s} onSaved={reload} onClose={close} />}
      {asked?.kind === "restore" && <Restore s={s} copy={asked.copy} onDone={reload} onClose={close} />}
      <Ask
        open={asked?.kind === "delete"}
        onClose={close}
        title={t("serverapps.copies.deleteTitle")}
        description={t("serverapps.shared.delete")}
        confirm={t("common.action.delete")}
        tone="danger"
        onConfirm={() => {
          if (asked?.kind !== "delete") return
          const { id } = asked.copy
          void tried(() => serverSharedDelete({ id, machine: s.machine }).finally(reload))
        }}
      />
    </>
  )
}

/** The shared folders of every server and their copies. */
export function SharedFolders() {
  const [busy, setBusy] = useState(false)
  const q = useShared(busy ? FAST : SLOW)
  const works = q.data?.some((s) => s.job?.status === "running") ?? false
  if (busy !== works) setBusy(works)
  return (
    <Read q={q}>
      {(all) => (
        <>
          {all.map((s) => (
            <One key={s.machine} s={s} several={all.length > 1} reload={q.reload} />
          ))}
        </>
      )}
    </Read>
  )
}
