import { Button, LoadError, MoreMenu } from "@popcan/ui"
import { useState } from "react"
import { stashPurge, type StashDeleted } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useNow } from "../../lib/use-now"
import type { Query } from "../../lib/use-query"
import { PurgeDialog } from "./dialogs"
import { Mark } from "./parts"
import { atText, daysLeft } from "./stash-model"

export function DeletedPage({
  list,
  onRestore,
  onPurged,
}: {
  list: Query<{ items: StashDeleted[] }>
  onRestore: (entry: StashDeleted) => Promise<unknown>
  onPurged: (name: string) => void
}) {
  const now = useNow(60_000)
  const [purging, setPurging] = useState<StashDeleted>()
  const [busy, setBusy] = useState<string>()
  const items = list.data?.items
  const restore = (entry: StashDeleted) => {
    setBusy(entry.id)
    void onRestore(entry).then(() => setBusy(undefined))
  }
  return (
    <div className="h-full min-h-0 min-w-0 overflow-y-auto">
      <div className="mx-auto grid w-full max-w-180 min-w-0 content-start gap-7 px-6 pt-12 pb-14 max-md:gap-5 max-md:px-4 max-md:pt-6">
        <header className="grid gap-1.5">
          <h2 className="text-3xl font-medium tracking-tight">{t("stash.deleted.title")}</h2>
          {items && (
            <p className="max-w-150 text-base text-pretty text-muted-foreground">
              {t(items.length > 0 ? "stash.deleted.text" : "stash.deleted.empty")}
            </p>
          )}
        </header>
        {list.error && !items && <LoadError {...kitProps.loadError} onRetry={list.reload} />}
        {items && items.length > 0 && (
          <ul className="divide-y divide-border border-t border-border">
            {items.map((entry) => {
              const left = t("stash.deleted.left", { count: daysLeft(entry.goneAt, now) })
              return (
                <li
                  key={entry.id}
                  aria-busy={busy === entry.id || undefined}
                  className="flex min-h-15 min-w-0 items-center gap-x-3.5 py-2.5 text-sm max-md:gap-x-2.5"
                >
                  <Mark item={entry} />
                  <div className="grid min-w-0 flex-1">
                    <span dir="auto" className="truncate font-medium">
                      {entry.name}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t("stash.deleted.when", { when: atText(entry.deletedAt, now) })}
                    </span>
                    {entry.unplaced && <span className="text-xs text-warn">{t("stash.unplaced.text")}</span>}
                    <span className="text-xs text-muted-foreground md:hidden">{left}</span>
                  </div>
                  <span className="shrink-0 text-muted-foreground tabular-nums max-md:hidden">{left}</span>
                  <Button
                    variant="ghost"
                    disabled={busy !== undefined}
                    aria-label={t("stash.deleted.backName", { name: entry.name })}
                    onClick={() => restore(entry)}
                  >
                    {t("stash.deleted.back")}
                  </Button>
                  <MoreMenu
                    size="md"
                    label={t("stash.more.of", { name: entry.name })}
                    items={[
                      {
                        id: "purge",
                        label: t("stash.purge.action"),
                        tone: "danger",
                        onSelect: () => setPurging(entry),
                      },
                    ]}
                  />
                </li>
              )
            })}
          </ul>
        )}
      </div>
      {purging && (
        <PurgeDialog
          name={purging.name}
          onClose={() => setPurging(undefined)}
          onDone={async () => {
            await stashPurge({ id: purging.id })
            setPurging(undefined)
            onPurged(purging.name)
          }}
        />
      )}
    </div>
  )
}
