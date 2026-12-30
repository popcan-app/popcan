import { Input, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { Search } from "lucide-react"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { MINE_PATH, SERVER_PATH } from "./paths"

/** The search and the choice between the shop and what is installed. */
export function Top({
  view,
  count,
  query,
  onQuery,
}: {
  view: "shop" | "mine"
  count: number
  query: string
  onQuery: (query: string) => void
}) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-3">
      <Input
        type="search"
        variant="search"
        enterKeyHint="search"
        aria-label={t("serverapps.shop.search")}
        placeholder={t("serverapps.shop.search")}
        maxLength={100}
        start={<Search aria-hidden />}
        value={query}
        onChange={(e) => onQuery(e.target.value)}
        className="min-h-10 min-w-0 flex-1 basis-60 max-md:min-h-11 max-md:text-base"
      />
      <SegmentedControl
        aria-label={t("serverapps.shop.show")}
        value={view}
        onValueChange={(next) => navigate(next === "mine" ? MINE_PATH : SERVER_PATH)}
        className="max-md:w-full max-md:[&>*]:min-h-10 max-md:[&>*]:flex-1"
      >
        <SegmentedControlItem value="shop">{t("serverapps.shop.shop")}</SegmentedControlItem>
        <SegmentedControlItem value="mine">{t("serverapps.shop.mine", { count })}</SegmentedControlItem>
      </SegmentedControl>
    </div>
  )
}
