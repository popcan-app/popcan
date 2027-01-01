import { useState } from "react"
import { serverAppsCopies, serverAppsRestore, serverAppsStartEmpty, type ServerAppDetail } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Act, Ask } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Notice, tried } from "./bits"
import { isLost } from "./model"

const AGAIN = 5_000

/** What to do about an app whose data is not on its server: the copy, or the owner's word that it begins empty. */
export function MissingData({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const now = useNow(60_000)
  const [asking, setAsking] = useState(false)
  const q = useQuery(`server-app-missing:${detail.id}`, () => serverAppsCopies({ app: detail.id }), AGAIN)
  const lost = isLost(detail)
  const last = q.data?.copies.find((c) => c.status === "done")
  const files = q.data?.files
  const act = (run: () => Promise<unknown>) => void tried(() => run().finally(reload))
  return (
    <Notice
      title={t(lost ? "serverapps.missing.lostTitle" : "serverapps.missing.title")}
      end={
        <>
          {last && (
            <Act variant="neutral" onClick={() => act(() => serverAppsRestore({ app: detail.id }, { copy: last.id }))}>
              {t("serverapps.action.bringBack")}
            </Act>
          )}
          {q.data && !last && <Act onClick={() => navigate("/backups")}>{t("serverapps.copies.toBackups")}</Act>}
          {!lost && <Act onClick={() => setAsking(true)}>{t("serverapps.action.startEmpty")}</Act>}
        </>
      }
    >
      <p>
        {!lost && detail.seatName
          ? t("serverapps.why.filesGone", { disk: detail.seatName })
          : t(lost ? "serverapps.why.lost" : "serverapps.why.noData")}
      </p>
      {last && <p>{t("serverapps.missing.copy", { when: saidWhen(last.created, now) })}</p>}
      {last && files && files.own > 0 && (
        <p>{t(files.made[last.id] === undefined ? "serverapps.missing.filesNone" : "serverapps.missing.files")}</p>
      )}
      {q.data && !last && <p>{t("serverapps.missing.none")}</p>}
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("serverapps.missing.emptyTitle", { title: detail.title || detail.id })}
        description={t("serverapps.missing.emptyText")}
        confirm={t("serverapps.action.startEmpty")}
        onConfirm={() => act(() => serverAppsStartEmpty({ app: detail.id }))}
      />
    </Notice>
  )
}
