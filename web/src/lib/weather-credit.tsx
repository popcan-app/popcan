import { viewsList, type RenderedView } from "../api/api.gen"
import { t } from "../i18n"
import { useQuery } from "./use-query"

const CREDIT = "https://api.met.no/"

/** Names the source of the weather, as its licence asks for. */
export function WeatherCredit() {
  return (
    <p className="text-xs text-muted-foreground">
      <a href={CREDIT} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2">
        {t("weather.credit")}
      </a>
    </p>
  )
}

/** The same below widgets or Wallet items, when one of them shows the weather. */
export function ViewsWeatherCredit({ kind }: { kind: RenderedView["kind"] }) {
  const q = useQuery("views-weather", () => viewsList(), 300_000)
  return q.data?.some((v) => v.kind === kind && v.weather && v.renderedAt) ? <WeatherCredit /> : null
}
