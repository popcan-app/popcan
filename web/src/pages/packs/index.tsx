import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { PageShell } from "../../shell/page-shell"
import { LIST_PATH } from "../apps-model"
import { Column } from "../server-apps/bits"
import { PacksList } from "./list"
import { PackPage } from "./pack"
import { PACKS_PATH, type PacksView } from "./paths"
import { SharePage } from "./share"
import { Sources } from "./sources"
import { Write } from "./write"

/** Ready-made work of other people: what there is, where it comes from, and how to make some. */
export function Packs({ view, servers }: { view: PacksView; servers: boolean }) {
  switch (view.kind) {
    case "pack":
      return <PackPage key={`${view.source}/${view.pack}`} source={view.source} pack={view.pack} />
    case "share":
      return <SharePage key={view.share} id={view.share} />
    default:
  }
  const list = view.kind === "list"
  const title = { list: "packs.title", sources: "packs.sources.title", write: "packs.write.title" } as const
  return (
    <PageShell
      section="apps"
      pageKey={`packs:${view.kind}`}
      title={t(title[view.kind])}
      onBack={() => navigate(list ? LIST_PATH : PACKS_PATH)}
      backLabel={t("common.action.back")}
    >
      <Column width={list ? "shop" : "text"}>
        {view.kind === "list" && <PacksList query={view.query} servers={servers} />}
        {view.kind === "sources" && <Sources />}
        {view.kind === "write" && <Write />}
      </Column>
    </PageShell>
  )
}
