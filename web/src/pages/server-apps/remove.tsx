import { Checkbox, Field, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import {
  backupsPlacesList,
  serverAppsPutAway,
  serverAppsPutAwayLook,
  serverAppsRemove,
  type ServerAppAwayLook,
  type ServerAppDetail,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { nameIn } from "../backups/words"
import { listed } from "../machines/model"
import { Act, Ask, Choose, Dlg, DlgActions, Group, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { awayHint, daysOptions, firstWay, type WayOut } from "./away-model"
import { tried } from "./bits"
import { isDiskAway } from "./model"
import { MINE_PATH } from "./paths"
import { StorageRemoval, StorageStays } from "./storage-line"

const MINUTE = 60_000

interface Props {
  detail: ServerAppDetail
  /** Where it goes on once the app is not in the list any more */
  then?: string
  reload: () => void
  onClose: () => void
}

/** Throws away a file that was never installed, or what a removed app left behind. */
function RemoveRest({ detail, then = MINE_PATH, onClose }: Props) {
  const draft = detail.state === "draft"
  const title = detail.title || detail.id
  return (
    <Ask
      open
      onClose={onClose}
      title={draft ? t("serverapps.remove.draft") : t("serverapps.away.deleteTitle", { title })}
      description={t(draft ? "serverapps.remove.draftText" : "serverapps.remove.dataHint")}
      confirm={t(draft ? "serverapps.remove.confirm" : "serverapps.away.delete")}
      onConfirm={() => {
        onClose()
        void tried(() =>
          serverAppsRemove({
            app: detail.id,
            ...(!draft && { data: true }),
          }).then(() => navigate(then, true)),
        )
      }}
    />
  )
}

function AwayPart({
  look,
  days,
  onDays,
  asIs,
  onAsIs,
  offers,
}: {
  look: ServerAppAwayLook
  days: number
  onDays: (days: number) => void
  asIs: boolean
  onAsIs: (on: boolean) => void
  offers: boolean
}) {
  const places = useQuery("backups-places", () => backupsPlacesList()).data?.items ?? []
  const names = look.places.map((id) => nameIn(places, id))
  return (
    <>
      <Group>
        {names.length > 0 && !look.noNew && <Row label={t("serverapps.away.ask.copy")} value={listed(names)} />}
        <Row label={t("serverapps.away.ask.days")} hint={days > 0 ? t("serverapps.away.staysText") : undefined}>
          <Choose
            label={t("serverapps.away.ask.days")}
            value={String(days)}
            onValueChange={(v) => onDays(Number(v))}
            options={daysOptions(look.days)}
          />
        </Row>
      </Group>
      {look.shared.length > 0 && <Quiet>{t("serverapps.away.ask.shared")}</Quiet>}
      {offers && (
        <Field layout="choice" label={t("serverapps.away.asIs")} description={t("serverapps.away.asIsHint")}>
          <Checkbox checked={asIs} onCheckedChange={(on) => onAsIs(on === true)} />
        </Field>
      )}
    </>
  )
}

function RemoveApp({ detail, then = MINE_PATH, reload, onClose }: Props) {
  const now = useNow(MINUTE)
  const q = useQuery(`server-app-away-look:${detail.id}`, () => serverAppsPutAwayLook({ app: detail.id }))
  const look = q.data
  const [picked, setPicked] = useState<WayOut>()
  const [days, setDays] = useState<number>()
  const [asIs, setAsIs] = useState(false)
  const [sure, setSure] = useState(false)
  const [buckets, setBuckets] = useState(false)
  const title = detail.title || detail.id
  const apart = isDiskAway(detail)
  const blocked = apart || !look || look.problem !== undefined
  const way = apart ? "keep" : (picked ?? firstWay(look))
  const off = detail.include.filter((x) => !x.use && x.data)
  const missed = detail.job?.kind === "putaway" && detail.job.status !== "done"
  const remove = (data: boolean) => {
    onClose()
    void tried(() =>
      serverAppsRemove({
        app: detail.id,
        ...(data && { data, ...(buckets && { buckets }) }),
      }).then(() => navigate(then, true)),
    )
  }
  const putAway = () => {
    onClose()
    void tried(() =>
      serverAppsPutAway({ app: detail.id }, { days: days ?? look?.days, ...(asIs && { asIs }) }).finally(reload),
    )
  }
  if (sure)
    return (
      <Ask
        open
        onClose={onClose}
        title={t("serverapps.away.deleteTitle", { title })}
        description={look ? t("serverapps.remove.goneText", { count: look.copies }) : t("serverapps.remove.dataHint")}
        confirm={t("serverapps.away.delete")}
        onConfirm={() => remove(true)}
      />
    )
  const act = {
    away: putAway,
    keep: () => remove(false),
    gone: () => setSure(true),
  }[way]
  const label = {
    away: t("serverapps.away.option"),
    keep: t("serverapps.remove.confirm"),
    gone: t("serverapps.remove.further"),
  }[way]
  const away = (
    <RadioGroupItem
      key="away"
      value="away"
      disabled={blocked}
      label={t("serverapps.away.option")}
      description={
        apart
          ? t("serverapps.remove.diskAway")
          : awayHint(look, q.error !== undefined, look && look.last > 0 ? saidWhen(look.last, now) : "")
      }
    />
  )
  const keep = (
    <RadioGroupItem
      key="keep"
      value="keep"
      label={t("serverapps.remove.keep")}
      description={t("serverapps.remove.keepHint")}
    />
  )
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.remove.title", { title })}
      description={t("serverapps.remove.text")}
      footer={
        <DlgActions
          danger={way === "gone"}
          onCancel={onClose}
          onDo={act}
          label={label}
          disabled={(!look && !q.error && !apart) || (way === "away" && (blocked || (look.broken && !asIs)))}
        />
      }
    >
      <RadioGroup
        variant="row"
        aria-label={t("serverapps.remove.choice")}
        value={way}
        onValueChange={(v) => setPicked(v === "away" || v === "gone" ? v : "keep")}
      >
        {!apart && firstWay(look) === "away" ? [away, keep] : [keep, away]}
        <RadioGroupItem
          value="gone"
          disabled={apart}
          label={t("serverapps.remove.gone")}
          description={t(apart ? "serverapps.remove.diskAway" : "serverapps.remove.goneHint")}
        />
      </RadioGroup>
      {way === "away" && look && !blocked && (
        <AwayPart
          look={look}
          days={days ?? look.days}
          onDays={setDays}
          asIs={asIs}
          onAsIs={setAsIs}
          offers={look.broken || missed}
        />
      )}
      {way === "away" && !blocked && <StorageStays buckets={detail.buckets} />}
      {way === "gone" && off.length > 0 && (
        <Quiet>{t("serverapps.remove.goneOff", { names: listed(off.map((x) => x.name)) })}</Quiet>
      )}
      {way === "gone" && <StorageRemoval buckets={detail.buckets} value={buckets} onValue={setBuckets} />}
      {(look?.problem === "off" || look?.problem === "place") && (
        <Act className="justify-self-start" onClick={() => navigate("/backups")}>
          {t("serverapps.copies.toBackups")}
        </Act>
      )}
    </Dlg>
  )
}

export const RemoveDialog = (props: Props) =>
  props.detail.state === "removed" || props.detail.state === "draft" ? (
    <RemoveRest {...props} />
  ) : (
    <RemoveApp {...props} />
  )
