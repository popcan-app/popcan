import { Empty, Input } from "@popcan/ui"
import { Search } from "lucide-react"
import { packsList, type PackRow } from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { Section } from "../server-apps/bits"
import { Act, OpenRow, Quiet } from "../settings/quiet"
import { findPacks, isHere, ofServer } from "./model"
import { PackItems } from "./parts"
import { packsPath, SOURCES_PATH, WRITE_PATH } from "./paths"

const SLOW = 30_000

export const usePacks = () => useQuery("packs", () => packsList(), SLOW)

function Rows({ rows, query, servers }: { rows: readonly PackRow[]; query: string; servers: boolean }) {
  const found = findPacks(rows, query).filter((r) => servers || isHere(r) || !ofServer(r))
  const free = found.filter((r) => !isHere(r) && !r.fits)
  const parts = [
    { id: "yours", rows: found.filter(isHere) },
    { id: "phone", rows: free.filter((r) => !ofServer(r)) },
    { id: "server", rows: free.filter(ofServer) },
    { id: "unfit", rows: found.filter((r) => !isHere(r) && r.fits) },
  ] as const
  if (found.length === 0)
    return query.trim() ? (
      <Empty
        title={t("packs.list.noMatch", { query: query.trim() })}
        description={t("packs.list.noMatchText")}
        action={<Act onClick={() => navigate(packsPath(), true)}>{t("packs.list.all")}</Act>}
      />
    ) : (
      <Empty title={t("packs.list.none")} description={t("packs.list.noneText")} />
    )
  return parts.map(
    (p) =>
      p.rows.length > 0 && (
        <Section key={p.id} title={t(`packs.list.${p.id}`)}>
          <PackItems label={t(`packs.list.${p.id}`)} rows={p.rows} />
        </Section>
      ),
  )
}

/** Every pack Popcan knows: those that are here, and what can be added. */
export function PacksList({ query, servers }: { query: string; servers: boolean }) {
  const q = usePacks()
  return (
    <>
      <div className="grid min-w-0 gap-4">
        <Quiet>{t("packs.intro")}</Quiet>
        <Input
          type="search"
          variant="search"
          enterKeyHint="search"
          aria-label={t("packs.search")}
          placeholder={t("packs.search")}
          maxLength={100}
          start={<Search aria-hidden />}
          value={query}
          onChange={(e) => navigate(packsPath(e.target.value), true)}
          className="min-h-10 max-md:min-h-11 max-md:text-base"
        />
      </div>
      <Loaded q={q}>{(rows) => <Rows rows={rows} query={query} servers={servers} />}</Loaded>
      <div className="grid divide-y divide-border border-y border-border">
        <OpenRow label={t("packs.sources.title")} hint={t("packs.sources.hint")} href={SOURCES_PATH} />
        <OpenRow label={t("packs.write.title")} hint={t("packs.write.hint")} href={WRITE_PATH} />
      </div>
    </>
  )
}
