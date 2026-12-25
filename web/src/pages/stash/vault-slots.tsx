import {
  Button,
  Dialog,
  DialogContent,
  Empty,
  LoadError,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Tag,
} from "@popcan/ui"
import { KeyRound } from "lucide-react"
import { useState } from "react"
import { stashList, stashSlotLink, stashSlots, type StashSlot, type StashSummary } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useQuery } from "../../lib/use-query"
import { EMPTY, SLOT_ENTRY_KINDS, emptySlots, slotDetail, slotId, slotOptions } from "./vault-slots-model"

function SlotRow({
  slot,
  entries,
  busy,
  onLink,
}: {
  slot: StashSlot
  entries: readonly StashSummary[]
  busy: boolean
  onLink: (entry: string) => void
}) {
  return (
    <li className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-3">
      <div className="flex min-w-0 items-center gap-2">
        <bdi className="min-w-0 flex-1 truncate text-sm font-semibold">{slot.title}</bdi>
        <Tag size="sm">{t(`stash.slots.kind.${slot.kind}`)}</Tag>
        <code className="min-w-0 truncate font-mono text-xs text-muted-foreground">{slot.key}</code>
      </div>
      <p className="text-xs [overflow-wrap:anywhere] text-muted-foreground">{slotDetail(slot)}</p>
      <Select value={slot.entry?.id ?? EMPTY} disabled={busy} onValueChange={(v) => onLink(v === EMPTY ? "" : v)}>
        <SelectTrigger aria-label={t("stash.slots.entry", { title: slot.title })} />
        <SelectContent>
          <SelectItem value={EMPTY}>{t("stash.slots.empty")}</SelectItem>
          {slotOptions(slot, entries).map((o) => (
            <SelectItem key={o.id} value={o.id}>
              {o.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </li>
  )
}

function SlotsDialog({
  slots,
  onClose,
  onChanged,
}: {
  slots: readonly StashSlot[]
  onClose: () => void
  onChanged: () => void
}) {
  const [busy, setBusy] = useState("")
  const [error, setError] = useState<string>()
  const entries = useQuery("stash-slot-entries", async () =>
    (await Promise.all(SLOT_ENTRY_KINDS.map((kind) => stashList({ kind, limit: 200 })))).flatMap((p) => p.items),
  )
  const link = (slot: StashSlot, entry: string) => {
    setBusy(slotId(slot))
    setError(undefined)
    stashSlotLink({ key: slot.key }, { entry, profile: slot.profile })
      .then(onChanged)
      .catch((e: unknown) => setError(e instanceof Error && e.message ? e.message : t("app.error")))
      .finally(() => setBusy(""))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("stash.slots.title")}
        description={t("stash.slots.description")}
      >
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        ) : null}
        {entries.error && !entries.data ? <LoadError {...kitProps.loadError} onRetry={entries.reload} /> : null}
        {slots.length === 0 ? (
          <Empty
            icon={<KeyRound />}
            title={t("stash.slots.none.title")}
            description={t("stash.slots.none.description")}
          />
        ) : (
          <ul className="grid max-h-120 min-w-0 gap-2 overflow-y-auto">
            {slots.map((s) => (
              <SlotRow
                key={slotId(s)}
                slot={s}
                entries={entries.data ?? []}
                busy={busy !== "" || !entries.data}
                onLink={(entry) => link(s, entry)}
              />
            ))}
          </ul>
        )}
      </DialogContent>
    </Dialog>
  )
}

export function SlotsButton() {
  const [open, setOpen] = useState(false)
  const slots = useQuery("stash-slots", () => stashSlots())
  const list = slots.data?.slots ?? []
  const empty = emptySlots(list)
  return (
    <>
      <Button onClick={() => setOpen(true)} disabled={!slots.data}>
        <KeyRound aria-hidden />
        {empty > 0 ? t("stash.slots.actionEmpty", { count: empty }) : t("stash.slots.title")}
      </Button>
      {open ? <SlotsDialog slots={list} onClose={() => setOpen(false)} onChanged={slots.reload} /> : null}
    </>
  )
}
