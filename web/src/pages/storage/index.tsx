import { Empty } from "@popcan/ui"
import { t } from "../../i18n"
import type { RouteProps } from "../../routes"
import { PageStandIn } from "../../shell/page-shell"
import { useShellStatus } from "../../shell/status"
import { OutsidePage, OwnPage } from "./add"
import { AtPage } from "./at"
import { BucketPage, OldPage } from "./bucket"
import { AddPage, MainPage } from "./page"
import { TABS } from "./paths"

const NotFound = () => (
  <PageStandIn title={t("app.notFound")}>
    <div className="grid h-full place-items-center">
      <Empty title={t("app.notFound")} />
    </div>
  </PageStandIn>
)

function View({ match: { params, query } }: RouteProps) {
  const { storage, bucket, tab, kind } = params
  const said = (name: string) => query.get(name) ?? undefined
  if (storage) return <AtPage key={storage} id={storage} test={said("test")} fresh={query.get("keys") === "new"} />
  if (bucket) {
    if (tab === "old") return <OldPage bucket={bucket} move={said("move")} />
    const part = tab === "move" ? tab : tab === undefined ? "files" : TABS.find((x) => x === tab)
    if (!part) return <NotFound />
    return <BucketPage key={bucket} name={bucket} part={part} folder={query.get("folder") ?? ""} to={said("to")} />
  }
  if (kind === "own") return <OwnPage />
  if (kind === "outside") return <OutsidePage test={said("test")} from={said("provider")} />
  if (kind) return <NotFound />
  return window.location.pathname.startsWith("/storage/add") ? <AddPage /> : <MainPage />
}

export default function StoragePage({ match }: RouteProps) {
  const { data } = useShellStatus()
  if (!data) return <PageStandIn section="storage">{null}</PageStandIn>
  return data.storage ? <View match={match} /> : <NotFound />
}
