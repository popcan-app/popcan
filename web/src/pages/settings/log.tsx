import { cn, Input } from "@popcan/ui"
import { Search } from "lucide-react"
import { useMemo, useState } from "react"
import { systemLog, type LogLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { clock } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useDebounced } from "../../lib/use-debounced"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "./body"
import { ByDay } from "./by-day"
import { useHead } from "./head"
import { Act, Choose, Quiet } from "./quiet"

const PAGE = 100

const Line = ({ line: { at, from, level, text } }: { line: LogLine }) => (
  <li className="grid min-w-0 grid-cols-[4rem_7rem_minmax(0,1fr)] gap-x-3 py-2.5 max-md:grid-cols-[4rem_minmax(0,1fr)]">
    <time className="text-muted-foreground tabular-nums">{clock(at / 1000)}</time>
    <bdi className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{from}</bdi>
    <span
      className={cn(
        "min-w-0 [overflow-wrap:anywhere] max-md:col-start-2",
        level === "error" && "text-danger",
        level === "warn" && "text-warn",
      )}
    >
      {level !== "info" && <span className="font-medium">{t(`settings.log.level.${level}`)}: </span>}
      <bdi dir="ltr">{text}</bdi>
    </span>
  </li>
)

/** What Popcan wrote down about its own work. */
export function Log({ now }: BodyProps) {
  const [query, setQuery] = useState("")
  const search = useDebounced(setQuery, 250)
  const [problems, setProblems] = useState(false)
  const key = `system-log:${problems}:${query}`
  const ask = (before?: number) => systemLog({ q: query || undefined, problems, before, limit: PAGE })
  const first = useQuery(key, () => ask())
  const [more, setMore] = useState<{ key: string; lines: LogLine[]; next?: number }>({ key: "", lines: [] })
  const extra = more.key === key ? more : undefined
  useHead(
    useMemo(
      () => ({
        description: t("settings.log.intro"),
        aside: (
          <Act onClick={() => void attempt(() => download("/api/v1/system/log/file", "popcan-server.log"))}>
            {t("common.action.download")}
          </Act>
        ),
      }),
      [],
    ),
  )
  return (
    <div className="grid min-w-0 gap-3">
      <div className="flex min-w-0 items-center gap-2">
        <Input
          type="search"
          variant="search"
          aria-label={t("settings.log.search")}
          placeholder={t("settings.log.search")}
          maxLength={100}
          onChange={(e) => search(e.target.value.trim())}
          start={<Search aria-hidden />}
          className="min-w-0 flex-1 max-md:min-h-11"
        />
        <Choose
          label={t("settings.log.show")}
          value={problems ? "problems" : "all"}
          onValueChange={(v) => setProblems(v === "problems")}
          options={[
            { value: "all", label: t("settings.log.all") },
            { value: "problems", label: t("settings.log.problems") },
          ]}
          className="me-0"
        />
      </div>
      <Loaded q={first}>
        {(page) => {
          const lines = [...page.lines, ...(extra?.lines ?? [])]
          const next = extra ? extra.next : page.next
          return (
            <>
              {lines.length === 0 && (
                <div role="status" className="py-4">
                  <Quiet>{t(query || problems ? "settings.log.noMatch" : "settings.log.empty")}</Quiet>
                </div>
              )}
              <ByDay list={lines} at={(l) => l.at / 1000} now={now}>
                {(l) => <Line key={l.n} line={l} />}
              </ByDay>
              {next !== undefined && (
                <Act
                  className="justify-self-start"
                  onClick={() =>
                    void attempt(async () => {
                      const older = await ask(next)
                      setMore({ key, lines: [...(extra?.lines ?? []), ...older.lines], next: older.next })
                    })
                  }
                >
                  {t("settings.log.more")}
                </Act>
              )}
            </>
          )
        }}
      </Loaded>
    </div>
  )
}
