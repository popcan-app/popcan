import { Button, InboxButton, NeedsYouItem, Popover, PopoverContent, PopoverTrigger } from "@popcan/ui"
import { HardDrive } from "lucide-react"
import { useId, useState } from "react"
import { inboxList, type Status } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { bytes } from "../lib/format"
import { Loaded } from "../lib/loaded"
import { useQuery } from "../lib/use-query"
import { AskRow, useNeedRows } from "../pages/ask-row"
import { needsOf, STORAGE_PATH } from "../pages/home-model"
import { sectionOf } from "./sections"
import type { Go } from "./sidebar"
import { useShellStatus } from "./status"

const SHOWN = 6

const disk = <HardDrive />

/** Says that the server's disk is nearly full; nothing while there is room. */
export function LowSpace({ status, go }: { status: Status | undefined; go: Go }) {
  if (!status?.lowSpace) return null
  return (
    <NeedsYouItem
      tone="warn"
      icon={disk}
      title={t("shell.lowSpace.title")}
      from={t("shell.lowSpace.text", { free: bytes(status.freeBytes), total: bytes(status.diskBytes) })}
      onClick={() => go(STORAGE_PATH)}
    />
  )
}

/** How many things wait for the owner, low space among them. */
export function needsCount(status: Status | undefined): number {
  return (status?.counts.needs ?? 0) + (status?.lowSpace ? 1 : 0)
}

function Waiting({ status, go }: { status: Status | undefined; go: Go }) {
  const heading = useId()
  const q = useQuery("shell-inbox", () => inboxList({ filter: "needs", limit: SHOWN }), 5_000)
  const { reload } = useShellStatus()
  const counts = q.data?.counts
  const needs = needsOf({ inbox: q.data?.items })
  const { list, opened, onOpen, onDone } = useNeedRows(needs, (counts?.needs ?? 0) - (q.data?.items.length ?? 0))
  const changed = () => {
    q.reload()
    reload()
  }
  return (
    <section aria-labelledby={heading} className="flex min-h-0 min-w-0 flex-col gap-1.5">
      <div className="flex min-w-0 items-baseline justify-between gap-2 px-1.5">
        <h2 id={heading} className="text-sm font-semibold">
          {t("inbox.title")}
        </h2>
        {counts ? (
          <span className="min-w-0 truncate text-xs text-muted-foreground tabular-nums">
            {t("inbox.status", { needs: counts.needs, unread: counts.unread })}
          </span>
        ) : null}
      </div>
      <LowSpace status={status} go={go} />
      <Loaded q={q}>
        {() =>
          list.rows.length === 0 ? (
            <p className="px-1.5 py-2 text-sm text-muted-foreground">{t("home.needs.none")}</p>
          ) : (
            <ul className="min-h-0 min-w-0 overflow-y-auto px-1.5 [scrollbar-width:thin]">
              {list.rows.map(({ need, done }) =>
                need.kind === "ask" ? (
                  <AskRow
                    key={need.id}
                    need={need}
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
            </ul>
          )
        }
      </Loaded>
      {list.more > 0 ? (
        <p className="px-1.5 text-xs text-muted-foreground">{t("shell.inbox.more", { count: list.more })}</p>
      ) : null}
      <Button variant="ghost" className="justify-self-stretch" onClick={() => go(sectionOf("inbox").path)}>
        {t("shell.inbox.seeAll")}
      </Button>
    </section>
  )
}

export function InboxBell({ status, size, go }: { status: Status | undefined; size?: "lg"; go: Go }) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <InboxButton {...kitProps.inboxButton} size={size} count={needsCount(status)} />
      </PopoverTrigger>
      <PopoverContent
        aria-label={t("inbox.title")}
        className="flex max-h-(--radix-popover-content-available-height) w-92 flex-col p-2.5"
      >
        <Waiting
          status={status}
          go={(path) => {
            setOpen(false)
            go(path)
          }}
        />
      </PopoverContent>
    </Popover>
  )
}
