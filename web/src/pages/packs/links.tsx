import { Button, Callout } from "@popcan/ui"
import { useState } from "react"
import { packsList, packsShare, type PackOrigin, type PackRow } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink, navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { authorNames, isHere, tried } from "./model"
import { packPath, sharePath } from "./paths"

/** The pack something here came with, or nothing when it is the owner's own. */
export function usePackOf(id: string | undefined): PackRow | undefined {
  const rows = useQuery(id ? "packs" : "packs:none", () => (id ? packsList() : Promise.resolve([]))).data
  return rows?.find((r) => r.header.id === id && isHere(r))
}

/** Begins to share something of the owner and opens the page that shows what would go out. */
export const shareIt = (slug: string) => tried(() => packsShare({ slug }).then((s) => navigate(sharePath(s.id))))

const ToPack = ({ row }: { row: PackRow }) => (
  <Button asChild size="sm">
    <a href={packPath(row.source, row.header.id)} onClick={followLink}>
      {t("packs.review.open")}
    </a>
  </Button>
)

/** Why a skill stands still although nothing is wrong with it here: its source took it back. */
export function PausedNotice({ slug, why }: { slug: string; why: string }) {
  const row = usePackOf(slug)
  return (
    <Callout
      className="m-2 shrink-0"
      tone="warn"
      title={t("packs.paused.title", { why })}
      actions={row && <ToPack row={row} />}
    >
      {t("packs.paused.text")}
    </Callout>
  )
}

/** Whose work waits for a yes, above the code of it. */
export function OriginLine({ origin }: { origin: PackOrigin }) {
  const row = usePackOf(origin.pack)
  return (
    <Callout
      tone="neutral"
      title={t("packs.review.origin", {
        source: origin.sourceName,
        names: authorNames(origin.authors),
        version: origin.version,
      })}
      actions={row && <ToPack row={row} />}
    />
  )
}

/** For a skill of the owner: give it to others. For one of a pack: its page. */
export function ShareSkill({ slug }: { slug: string }) {
  const row = usePackOf(slug)
  const [busy, setBusy] = useState(false)
  if (row) return <ToPack row={row} />
  return (
    <div className="grid min-w-0 justify-items-start gap-1.5">
      <Button
        size="sm"
        loading={busy}
        onClick={() => {
          setBusy(true)
          void shareIt(slug).then(() => setBusy(false))
        }}
      >
        {t("packs.share.do")}
      </Button>
      <p className="text-xs text-muted-foreground">{t("packs.share.hint")}</p>
    </div>
  )
}
