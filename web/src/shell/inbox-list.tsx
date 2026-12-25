import { Button, NeedsYouStrip } from "@popcan/ui"
import { inboxList, type Status } from "../api/api.gen"
import { t } from "../i18n"
import { bytes } from "../lib/format"
import { Loaded } from "../lib/loaded"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { STORAGE_PATH } from "../pages/addresses"
import { needsOf } from "../pages/home-model"
import { AskRow, useNeedRows } from "../pages/requests/ask-row"
import { sectionOf } from "./sections"
import type { Go } from "./sidebar"
import { useShellStatus } from "./status"

const WIDE = 4
const NARROW = 3

export default function InboxList({ status, go }: { status: Status | undefined; go: Go }) {
  const shown = useNarrow() ? NARROW : WIDE
  const q = useQuery("shell-inbox", () => inboxList({ filter: "needs", limit: WIDE }), 5_000)
  const { reload } = useShellStatus()
  const counts = q.data?.counts
  const needs = needsOf({ inbox: q.data?.items })
  const { list, opened, onOpen, onDone } = useNeedRows(needs, (counts?.needs ?? 0) - (q.data?.items.length ?? 0), shown)
  const changed = () => {
    q.reload()
    reload()
  }
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto px-4 pt-4 [scrollbar-width:thin]">
        <Loaded q={q}>
          {() => (
            <>
              <NeedsYouStrip count={list.waiting} title={t("requests.bell.title", { count: list.waiting })}>
                {list.rows.map(({ need, done }) =>
                  need.kind === "ask" ? (
                    <AskRow
                      key={need.id}
                      need={need}
                      place="bell"
                      done={done}
                      open={opened.has(need.id)}
                      onOpen={(open) => onOpen(need.id, open)}
                      onDone={(answered, text) => {
                        onDone(answered, text)
                        changed()
                      }}
                      onChanged={changed}
                      go={go}
                    />
                  ) : null,
                )}
              </NeedsYouStrip>
              {list.rows.length === 0 && (
                <p className="ps-3.75 pb-4 text-sm text-muted-foreground">{t("requests.bell.empty")}</p>
              )}
            </>
          )}
        </Loaded>
      </div>
      {status?.lowSpace && (
        <div className="flex min-w-0 shrink-0 items-center gap-3 border-t border-border py-2 ps-4 pe-2">
          <p className="min-w-0 flex-1 text-sm font-medium">
            {t("requests.bell.space", { free: bytes(status.freeBytes) })}
          </p>
          <Button
            variant="ghost"
            className="bg-selected not-disabled:not-aria-disabled:hover:bg-selected max-md:min-h-11"
            onClick={() => go(STORAGE_PATH)}
          >
            {t("requests.bell.spaceAction")}
          </Button>
        </div>
      )}
      <div className="flex min-w-0 shrink-0 items-center justify-between gap-2 border-t border-border px-2 py-1.5">
        <Button variant="quiet" className="max-md:min-h-11" onClick={() => go(sectionOf("inbox").path)}>
          {list.more > 0 ? t("requests.bell.seeCount", { count: counts?.needs ?? 0 }) : t("requests.bell.seeAll")}
        </Button>
        {counts && (
          <span className="pe-2 text-xs text-muted-foreground tabular-nums">
            {t("requests.bell.unread", { count: counts.unread })}
          </span>
        )}
      </div>
    </div>
  )
}
