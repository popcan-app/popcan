import type { ReactNode } from "react"
import { serverShelfNotice, serverShelfNoticeAgree } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { Dlg, DlgActions } from "../settings/quiet"
import { Out } from "./bits"
import { MINE_PATH } from "./paths"

/** Shows the shop, or an app of it, once the owner agreed to its notice, which the server remembers. */
export function AfterNotice({ onAgreed, children }: { onAgreed?: () => void; children: ReactNode }) {
  const q = useQuery("server-shelf-notice", () => serverShelfNotice())
  const { busy, error, act } = useAct(q.reload)
  return (
    <Loaded q={q}>
      {({ agreed, version, source }) =>
        agreed ? (
          children
        ) : (
          <Dlg
            sticky
            onClose={() => navigate(MINE_PATH, true)}
            title={t("serverapps.notice.title")}
            footer={
              <DlgActions
                onCancel={() => navigate(MINE_PATH, true)}
                label={t("serverapps.notice.agree")}
                busy={busy !== undefined}
                onDo={() => act("agree", () => serverShelfNoticeAgree({ version }).then(onAgreed))}
              />
            }
          >
            <div className="grid gap-3 text-base text-pretty">
              <p>{t("serverapps.notice.makers")}</p>
              <p>{t("serverapps.notice.risk", { checked: t("serverapps.offer.checked") })}</p>
              <p>{t("serverapps.notice.pictures")}</p>
              <p className="flex flex-wrap gap-x-4 gap-y-1">
                <Out href={source.page}>{t("serverapps.notice.list", { name: source.name })}</Out>
                <Out href={source.licenceAt}>{t("serverapps.notice.licence", { licence: source.licence })}</Out>
              </p>
            </div>
            <ErrorLine text={error} />
          </Dlg>
        )
      }
    </Loaded>
  )
}
