import { Empty } from "@popcan/ui"
import { t } from "../../i18n"
import { PageStandIn } from "../../shell/page-shell"
import { useShellStatus } from "../../shell/status"

export default function StoragePage() {
  if (useShellStatus().data?.storage) return <PageStandIn section="storage">{null}</PageStandIn>
  return (
    <PageStandIn title={t("app.notFound")}>
      <div className="grid h-full place-items-center">
        <Empty title={t("app.notFound")} />
      </div>
    </PageStandIn>
  )
}
