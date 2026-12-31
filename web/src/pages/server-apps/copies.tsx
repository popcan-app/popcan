import { Checkbox, Field, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import {
  backupsPlacesList,
  serverAppsCopies,
  serverAppsCopy,
  serverAppsCopyDelete,
  serverAppsCopyPlan,
  serverAppsRestore,
  type BackupPlace,
  type ServerAppCopies,
  type ServerAppCopy,
  type ServerAppCopyPlan,
  type ServerAppDetail,
  type ServerAppKeptFiles,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { PlacesField } from "../backups/plan"
import { nameIn, PRESET } from "../backups/words"
import { listed } from "../machines/model"
import { Act, Ask, Dlg, DlgActions, Group, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Lead, Notice, tried } from "./bits"
import { Read } from "./failed"
import { offIn } from "./include-model"
import { works } from "./model"
import { serverAppPath } from "./paths"
import { SharedRow } from "./shared"

const SLOW = 30_000
const FAST = 2_000
const PRESETS = ["light", "full", "off"] as const
const TRIGGER = {
  manual: "serverapps.copies.trigger.manual",
  schedule: "serverapps.copies.trigger.schedule",
  "before-update": "serverapps.copies.trigger.beforeUpdate",
  "before-restore": "serverapps.copies.trigger.beforeRestore",
} as const

/** Whether a copy was made by another version of the app than the one that runs. */
const isOther = (c: ServerAppCopy, d: ServerAppDetail): boolean =>
  c.images.length > 0 && c.plan !== d.plan && c.images.some((i) => !d.services.some((s) => s.image === i))

export function PlanDialog({
  title,
  plan,
  offText,
  places,
  save: put,
  onSaved,
  onClose,
  children,
}: {
  title: string
  plan: ServerAppCopyPlan
  offText?: string
  save: (plan: ServerAppCopyPlan) => Promise<unknown>
  children?: ReactNode
  places: readonly BackupPlace[]
  onSaved: () => void
  onClose: () => void
}) {
  const [preset, setPreset] = useState(plan.preset)
  const [to, setTo] = useState<readonly string[]>()
  const [busy, setBusy] = useState(false)
  const chosen = to ?? (plan.places.length > 0 ? plan.places : places.filter((p) => p.used).map((p) => p.id))
  const save = () => {
    setBusy(true)
    void tried(async () => {
      await put({ preset, places: [...(to?.length ? to : plan.places)] })
      onSaved()
      onClose()
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={title}
      footer={
        <DlgActions
          onCancel={onClose}
          onDo={save}
          label={t("common.action.save")}
          busy={busy}
          disabled={preset !== "off" && to?.length === 0}
        />
      }
    >
      {children}
      <RadioGroup
        variant="row"
        aria-label={title}
        value={preset}
        onValueChange={(v) => setPreset(PRESETS.find((p) => p === v) ?? preset)}
      >
        {PRESETS.map((id) => (
          <RadioGroupItem
            key={id}
            value={id}
            label={t(PRESET[id].name)}
            description={(id === "off" && offText) || t(`serverapps.copies.plan.${id}`)}
          />
        ))}
      </RadioGroup>
      {preset !== "off" && <PlacesField places={places} to={chosen} onChange={setTo} />}
    </Dlg>
  )
}

const fits = (files: ServerAppKeptFiles | undefined, copy: ServerAppCopy): number | undefined =>
  files && files.own > 0 && !files.moving ? files.made[copy.id] : undefined

function FilesBack({
  files,
  made,
  now,
  on,
  onChange,
}: {
  files: ServerAppKeptFiles
  made: number | undefined
  now: number
  on: boolean
  onChange: (on: boolean) => void
}) {
  return (
    <>
      {made !== undefined && (
        <Field
          layout="choice"
          label={t("serverapps.copies.files")}
          description={t("serverapps.copies.filesHint", { when: saidWhen(made, now) })}
        >
          <Checkbox checked={on} onCheckedChange={(v) => onChange(v === true)} />
        </Field>
      )}
      {files.own > 0 && made === undefined && (
        <p className="text-sm">{t(files.moving ? "serverapps.copies.filesMoving" : "serverapps.copies.filesNone")}</p>
      )}
      {files.outside > 0 && <p className="text-sm">{t("serverapps.copies.filesOutside")}</p>}
    </>
  )
}

function RestoreDialog({
  detail,
  copy,
  files,
  now,
  when,
  canKeep,
  reload,
  onClose,
}: {
  detail: ServerAppDetail
  copy: ServerAppCopy
  files: ServerAppKeptFiles | undefined
  now: number
  when: string
  canKeep: boolean
  reload: () => void
  onClose: () => void
}) {
  const made = fits(files, copy)
  const off = offIn(copy, detail)
  const [keep, setKeep] = useState(canKeep)
  const [back, setBack] = useState(true)
  const [busy, setBusy] = useState(false)
  const restore = () => {
    setBusy(true)
    void tried(async () => {
      await serverAppsRestore(
        { app: detail.id },
        { copy: copy.id, ...(keep && { keep }), ...(back && made !== undefined && { files: true }) },
      )
      reload()
      navigate(serverAppPath(detail.id), true)
    }).then(() => {
      setBusy(false)
      onClose()
    })
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.copies.restoreTitle")}
      description={t("serverapps.copies.restoreText", { title: detail.title || detail.id, when })}
      footer={
        <DlgActions danger onCancel={onClose} onDo={restore} busy={busy} label={t("serverapps.copies.restore")} />
      }
    >
      {isOther(copy, detail) && <p className="text-sm">{t("serverapps.copies.restoreOther")}</p>}
      {off.length > 0 && (
        <p className="text-sm">
          {t("serverapps.copies.restoreOff", { count: off.length, names: listed(off.map((x) => x.name)) })}
        </p>
      )}
      {!canKeep && <p className="text-sm">{t("serverapps.copies.keepNot")}</p>}
      {canKeep && (
        <Field layout="choice" label={t("serverapps.copies.keep")} description={t("serverapps.copies.keepHint")}>
          <Checkbox checked={keep} onCheckedChange={(on) => setKeep(on === true)} />
        </Field>
      )}
      {files && <FilesBack files={files} made={made} now={now} on={back} onChange={setBack} />}
    </Dlg>
  )
}

/** Until a copy is there, it is lost with the places that have it. */
export const onItsWay = (copy: ServerAppCopy, places: readonly BackupPlace[]): string =>
  t("backups.spot.onWay", { names: listed(copy.waiting.map((id) => nameIn(places, id))) })

export function CopyRow({
  copy,
  detail,
  places,
  now,
  busy,
  onRestore,
  onDelete,
}: {
  copy: ServerAppCopy
  detail?: ServerAppDetail
  places: readonly BackupPlace[]
  now: number
  busy: boolean
  onRestore: () => void
  onDelete: () => void
}) {
  const when = saidWhen(copy.created, now)
  const names = copy.places.map((id) => nameIn(places, id))
  const facts =
    copy.status === "done"
      ? [
          t(TRIGGER[copy.trigger]),
          detail && isOther(copy, detail) && t("serverapps.copies.other"),
          names.length > 0 && t("serverapps.copies.places", { names: listed(names) }),
          copy.waiting.length > 0 && onItsWay(copy, places),
          Boolean(copy.unread) && t("backups.own.unread", { count: copy.unread ?? 0 }),
          copy.until > 0 && t("serverapps.copies.until", { date: shortDate(copy.until) }),
        ].filter((x) => x !== false)
      : [t(copy.status === "running" ? "serverapps.copies.running" : "serverapps.copies.failed")]
  return (
    <Row
      label={when.charAt(0).toUpperCase() + when.slice(1)}
      hint={facts.join(" · ")}
      value={copy.size > 0 ? bytes(copy.size) : undefined}
    >
      {copy.status !== "running" && (
        <>
          {copy.status === "done" && (
            <Act aria-label={t("serverapps.copies.restoreOf", { when })} disabled={busy} onClick={onRestore}>
              {t("serverapps.copies.restore")}
            </Act>
          )}
          <Act
            variant="danger-ghost"
            aria-label={t("serverapps.copies.deleteOf", { when })}
            disabled={busy}
            onClick={onDelete}
          >
            {t("common.action.delete")}
          </Act>
        </>
      )}
    </Row>
  )
}

type Asked = { kind: "plan" } | { kind: "restore" | "delete"; copy: ServerAppCopy }

function Copies({
  detail,
  data,
  places,
  reload,
}: {
  detail: ServerAppDetail
  data: ServerAppCopies
  places: readonly BackupPlace[]
  reload: () => void
}) {
  const now = useNow(60_000)
  const [asked, setAsked] = useState<Asked>()
  const busy = works(detail.job)
  const { copies, plan, problem } = data
  const last = copies.find((c) => c.status === "done")
  const close = () => setAsked(undefined)
  const preset = t(PRESET[plan.preset].name)
  return (
    <>
      <Lead
        title={last ? t("serverapps.copies.last", { when: saidWhen(last.created, now) }) : t("serverapps.copies.none")}
        end={
          <Act
            variant="neutral"
            disabled={busy || problem !== undefined}
            onClick={() => void tried(() => serverAppsCopy({ app: detail.id }).finally(reload))}
          >
            {t("serverapps.copies.make")}
          </Act>
        }
      >
        {last && last.waiting.length > 0 && <p>{onItsWay(last, places)}</p>}
        {!last && data.first && <p>{t(`serverapps.copies.first.${data.first}`)}</p>}
        <p>{t("serverapps.copies.about")}</p>
      </Lead>
      {detail.shared.length > 0 && (
        <Group>
          <SharedRow detail={detail} />
        </Group>
      )}
      {problem && (
        <Notice
          title={t("serverapps.copies.problem.title")}
          end={
            (problem === "off" || problem === "place") && (
              <Act onClick={() => navigate("/backups")}>{t("serverapps.copies.toBackups")}</Act>
            )
          }
        >
          {t(`serverapps.copies.problem.${problem}`)}
        </Notice>
      )}
      <Group>
        <Row label={t("serverapps.copies.plan.title")} hint={t(`serverapps.copies.plan.${plan.preset}`)} value={preset}>
          <Act onClick={() => setAsked({ kind: "plan" })}>{t("serverapps.area.change")}</Act>
        </Row>
      </Group>
      {copies.length > 0 && (
        <Group title={t("serverapps.copies.list")}>
          {copies.map((c) => (
            <CopyRow
              key={c.id}
              copy={c}
              detail={detail}
              places={places}
              now={now}
              busy={busy}
              onRestore={() => setAsked({ kind: "restore", copy: c })}
              onDelete={() => setAsked({ kind: "delete", copy: c })}
            />
          ))}
        </Group>
      )}
      {asked?.kind === "plan" && (
        <PlanDialog
          title={t("serverapps.copies.plan.ask", { title: detail.title || detail.id })}
          plan={plan}
          places={places}
          save={(next) => serverAppsCopyPlan({ app: detail.id }, next)}
          onSaved={reload}
          onClose={close}
        />
      )}
      {asked?.kind === "restore" && (
        <RestoreDialog
          detail={detail}
          copy={asked.copy}
          files={data.files}
          now={now}
          when={saidWhen(asked.copy.created, now)}
          canKeep={problem === undefined}
          reload={reload}
          onClose={close}
        />
      )}
      <Ask
        open={asked?.kind === "delete"}
        onClose={close}
        title={t("serverapps.copies.deleteTitle")}
        description={[
          t("serverapps.copies.deleteText"),
          detail.back?.kind === "update" &&
            asked?.kind === "delete" &&
            asked.copy.trigger === "before-update" &&
            t("serverapps.copies.deleteBack"),
        ]
          .filter(Boolean)
          .join(" ")}
        confirm={t("common.action.delete")}
        tone="danger"
        onConfirm={() => {
          if (asked?.kind !== "delete") return
          const { id } = asked.copy
          void tried(() => serverAppsCopyDelete({ app: detail.id, id }).finally(reload))
        }}
      />
    </>
  )
}

export function AppCopies({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const q = useQuery(
    `server-app-copies:${detail.id}`,
    () => serverAppsCopies({ app: detail.id }),
    works(detail.job) ? FAST : SLOW,
  )
  const places = useQuery("backups-places", () => backupsPlacesList()).data?.items ?? []
  return (
    <Read q={q}>
      {(data) => (
        <Copies
          detail={detail}
          data={data}
          places={places}
          reload={() => {
            q.reload()
            reload()
          }}
        />
      )}
    </Read>
  )
}
