import { Button, Input, LoadError, SettingsGroup, SettingsRow, Switch } from "@popcan/ui"
import { Download, Search } from "lucide-react"
import { useState } from "react"
import { systemLog, type LogLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { dateTime } from "../../lib/format"
import { useDebounced } from "../../lib/use-debounced"
import { useQuery } from "../../lib/use-query"

const PAGE = 100

/** What Popcan wrote down about its own work. */
export function Log() {
  const [query, setQuery] = useState("")
  const search = useDebounced(setQuery, 250)
  const [problems, setProblems] = useState(false)
  const key = `system-log:${problems}:${query}`
  const ask = (before?: number) => systemLog({ q: query || undefined, problems, before, limit: PAGE })
  const first = useQuery(key, () => ask())
  const [more, setMore] = useState<{ key: string; lines: LogLine[]; next?: number }>({ key: "", lines: [] })
  const extra = more.key === key ? more : undefined
  const lines = [...(first.data?.lines ?? []), ...(extra?.lines ?? [])]
  const next = extra ? extra.next : first.data?.next
  return (
    <>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Input
          type="search"
          variant="search"
          aria-label={t("settings.log.search")}
          placeholder={t("settings.log.search")}
          maxLength={100}
          onChange={(e) => search(e.target.value.trim())}
          start={<Search aria-hidden />}
          className="min-w-0 flex-1 basis-60"
        />
        <Button onClick={() => void attempt(() => download("/api/v1/system/log/file", "popcan-server.log"))}>
          <Download aria-hidden />
          {t("common.action.download")}
        </Button>
      </div>
      <SettingsGroup>
        <SettingsRow label={t("settings.log.problems")}>
          <Switch aria-label={t("settings.log.problems")} checked={problems} onCheckedChange={setProblems} />
        </SettingsRow>
      </SettingsGroup>
      {first.error && !first.data ? <LoadError {...kitProps.loadError} onRetry={first.reload} /> : null}
      {first.data && lines.length === 0 ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t("settings.log.empty")}
        </p>
      ) : null}
      <ol aria-label={t("settings.map.log.label")} className="grid min-w-0 divide-y divide-border">
        {lines.map((l) => (
          <li key={l.n} className="grid min-w-0 gap-0.5 py-2 text-sm">
            <span className="flex min-w-0 flex-wrap gap-x-2 text-xs text-muted-foreground">
              <span className="tabular-nums">{dateTime(l.at / 1000)}</span>
              <bdi>{l.from}</bdi>
              {l.level === "info" ? null : (
                <span className={l.level === "error" ? "text-danger" : "text-warn"}>
                  {t(`settings.log.level.${l.level}`)}
                </span>
              )}
            </span>
            <span dir="ltr" className="min-w-0 font-mono text-xs [overflow-wrap:anywhere]">
              {l.text}
            </span>
          </li>
        ))}
      </ol>
      {next === undefined ? null : (
        <Button
          className="justify-self-start"
          onClick={() =>
            void attempt(async () => {
              const page = await ask(next)
              setMore({ key, lines: [...(extra?.lines ?? []), ...page.lines], next: page.next })
            })
          }
        >
          {t("app.loadMore")}
        </Button>
      )}
    </>
  )
}
