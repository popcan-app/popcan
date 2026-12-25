import { Button, Dialog, DialogContent, Empty, LoadError, VaultKindIcon } from "@popcan/ui"
import { Trash2 } from "lucide-react"
import { useCallback, useState } from "react"
import { stashDeleted, stashRestore, type StashDeleted } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, useAct } from "../../lib/act"
import { dateTime } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { shownKind } from "./vault-model"

export function DeletedList({
  entries,
  busy,
  onRestore,
}: {
  entries: readonly StashDeleted[]
  busy: string | undefined
  onRestore: (entry: StashDeleted) => void
}) {
  if (entries.length === 0) return <Empty icon={<Trash2 />} title={t("stash.deleted.empty")} />
  return (
    <ul className="grid max-h-120 min-w-0 gap-2 overflow-y-auto">
      {entries.map((e) => (
        <li
          key={e.id}
          className="flex min-w-0 items-center gap-3 rounded-lg border border-border bg-surface p-3"
          aria-busy={busy === e.id || undefined}
        >
          <VaultKindIcon kind={shownKind(e)} />
          <div className="grid min-w-0 flex-1 gap-0.5">
            <bdi className="min-w-0 truncate text-sm font-semibold">{e.name}</bdi>
            <span className="text-xs text-muted-foreground">
              {t("stash.deleted.when", { time: dateTime(e.deletedAt), gone: dateTime(e.goneAt) })}
            </span>
          </div>
          <Button
            size="sm"
            disabled={busy !== undefined}
            aria-label={t("stash.deleted.restoreName", { name: e.name })}
            onClick={() => onRestore(e)}
          >
            {t("stash.deleted.restore")}
          </Button>
        </li>
      ))}
    </ul>
  )
}

function DeletedDialog({ onClose, onRestored }: { onClose: () => void; onRestored: () => void }) {
  const deleted = useQuery("stash-deleted", () => stashDeleted())
  const [back, setBack] = useState("")
  const { reload } = deleted
  const after = useCallback(() => {
    reload()
    onRestored()
  }, [reload, onRestored])
  const { busy, error, act } = useAct(after)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("stash.deleted.title")}
        description={t("stash.deleted.description")}
      >
        <ErrorLine text={error} />
        <p role="status" className="text-sm empty:hidden">
          {back ? t("stash.deleted.restored", { name: back }) : null}
        </p>
        {deleted.data ? (
          <DeletedList
            entries={deleted.data.items}
            busy={busy}
            onRestore={(e) => {
              setBack("")
              act(e.id, () => stashRestore({ id: e.id }).then((r) => setBack(r.name)))
            }}
          />
        ) : deleted.error ? (
          <LoadError {...kitProps.loadError} onRetry={reload} />
        ) : null}
      </DialogContent>
    </Dialog>
  )
}

export function DeletedButton({ onRestored }: { onRestored: () => void }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Trash2 aria-hidden />
        {t("stash.deleted.title")}
      </Button>
      {open ? <DeletedDialog onClose={() => setOpen(false)} onRestored={onRestored} /> : null}
    </>
  )
}
