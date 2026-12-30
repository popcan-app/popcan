import { packsList } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { Title } from "../apps/parts"
import { PackItems } from "./parts"

/** Packs for an app of the phone, on its pages. Nothing while there is none. */
export function MadeByOthers({ app }: { app: string }) {
  const rows = useQuery(`packs:app:${app}`, () => packsList({ app })).data
  if (!rows || rows.length === 0) return null
  return (
    <section aria-label={t("packs.made.title")} className="grid min-w-0 gap-2">
      <Title>{t("packs.made.title")}</Title>
      <p className="text-sm text-muted-foreground">{t("packs.made.text")}</p>
      <PackItems label={t("packs.made.title")} rows={rows} />
    </section>
  )
}
