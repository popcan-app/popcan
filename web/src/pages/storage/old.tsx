import { useState } from "react"
import { bucketMoveClean, type StorageOldFiles } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { saidWhen } from "../settings/said"
import { Ask } from "../settings/quiet"
import { Acts, Btn, Heads, Missing, Note, Pairs, Tile, Top, tried, useIcons } from "./bits"
import { appOf, filesText } from "./model"
import type { All } from "./page"
import { STORAGES } from "./paths"

function OldFiles({ o, all, reload }: { o: StorageOldFiles; all: All; reload: () => void }) {
  const now = useNow(60_000)
  const iconOf = useIcons()
  const [asks, setAsks] = useState(false)
  const [busy, setBusy] = useState(false)
  const of = all.buckets.find((b) => b.name === o.bucket)
  const outside = all.page.storages.find((s) => s.id === o.storage)?.kind === "outside"
  const size = bytes(o.bytes)
  const clean = (remove: boolean) => {
    setBusy(true)
    void tried(() =>
      bucketMoveClean({ bucket: o.bucket }, { move: o.move, remove }).then(() => {
        reload()
        navigate(STORAGES, true)
      }),
    ).then(() => setBusy(false))
  }
  return (
    <>
      <Top
        title={t("storage.old.title", { name: o.storageName })}
        media={<Tile name={of ? appOf(of) : o.bucket} src={iconOf(of?.app)} faded size="xl" />}
      >
        <p>{t("storage.old.text", { size, bucket: o.bucket, when: saidWhen(o.since, now) })}</p>
      </Top>
      <Pairs
        rows={[
          [t("storage.old.files"), t("storage.plan.filesValue", { count: filesText(o.files), size })],
          [t("storage.old.since"), shortDate(o.since)],
          [
            t("storage.old.goBack"),
            o.until > 0 ? t("storage.old.until", { date: shortDate(o.until) }) : t("storage.old.over"),
          ],
          ...(outside ? [[t("storage.old.costs"), t("storage.old.costsText", { name: o.storageName })] as const] : []),
        ]}
      />
      {o.lossy && (
        <Heads title={t("storage.old.lossy")}>
          <p>{t("storage.old.lossyText")}</p>
        </Heads>
      )}
      <Acts>
        <Btn main={!o.lossy} loading={busy} onClick={() => setAsks(true)}>
          {t("storage.old.delete")}
        </Btn>
        {!o.kept && (
          <Btn disabled={busy} onClick={() => clean(false)}>
            {t("storage.old.keep")}
          </Btn>
        )}
      </Acts>
      <Note>
        {o.kept && `${t("storage.old.kept")} `}
        {t("storage.old.note")}
      </Note>
      <Ask
        open={asks}
        onClose={() => setAsks(false)}
        title={t("storage.old.deleteTitle")}
        description={
          <>
            {o.lossy ? t("storage.done.lossyAsk", { name: o.storageName }) : t("storage.old.deleteText")}{" "}
            {o.given && `${t("storage.old.deleteGiven", { name: o.storageName })} `}
            {o.until > 0 && `${t("storage.old.deleteBack")} `}
            {!outside && t("storage.old.deleteOlder")}
          </>
        }
        confirm={t("storage.old.deleteDo", { size })}
        tone="danger"
        onConfirm={() => clean(true)}
      />
    </>
  )
}

/** The files a move left behind, also when the bucket is gone with its app. */
export function Old({ bucket, move, all, reload }: { bucket: string; move?: string; all: All; reload: () => void }) {
  const mine = all.page.old.filter((o) => o.bucket === bucket)
  const o = mine.find((x) => x.move === move) ?? mine[0]
  return o ? (
    <OldFiles o={o} all={all} reload={reload} />
  ) : (
    <Missing title={t("storage.old.gone")} text={t("storage.old.goneText")} />
  )
}
