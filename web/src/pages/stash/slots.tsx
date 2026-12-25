import { Button, Empty, LoadError, Select, SelectContent, SelectItem, SelectTrigger } from "@popcan/ui"
import { stashSlotLink, type StashSlot } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { Ask, hairline } from "./parts"
import { allItems, useRun } from "./run"
import { EMPTY, SLOT_ENTRY_KINDS, slotDetail, slotId, slotOptions, slotTakes } from "./slots-model"
import { KIND_NAMES } from "./stash-model"

export function SlotsDialog({
  slots,
  onChanged,
  onClose,
}: {
  slots: readonly StashSlot[]
  onChanged: () => void
  onClose: () => void
}) {
  const { busy, error, run } = useRun()
  const items = useQuery("stash-slot-items", async () =>
    (await Promise.all(SLOT_ENTRY_KINDS.map((kind) => allItems(kind)))).flat(),
  )
  const choose = (slot: StashSlot, entry: string) =>
    run(async () => {
      await stashSlotLink({ key: slot.key }, { entry, profile: slot.profile })
      onChanged()
    })
  return (
    <Ask
      title={t("stash.slots.title")}
      className={slots.length > 0 ? hairline : undefined}
      description={t("stash.slots.text")}
      onClose={onClose}
      footer={
        <Button variant="neutral" onClick={onClose}>
          {t("common.action.done")}
        </Button>
      }
    >
      <ErrorLine text={error} />
      {items.error && !items.data && <LoadError {...kitProps.loadError} onRetry={items.reload} />}
      {slots.length === 0 ? (
        <Empty title={t("stash.slots.none")} description={t("stash.slots.noneText")} />
      ) : (
        <ul className="mt-2 divide-y divide-border border-t border-border">
          {slots.map((slot) => {
            const waits = items.data?.some((e) => e.id === slot.entry?.id && e.unplaced)
            const manyKinds = slotTakes(slot).length > 1
            return (
              <li
                key={slotId(slot)}
                className="grid min-h-14 min-w-0 grid-cols-[minmax(0,1fr)_11rem] items-center gap-x-4 gap-y-2 py-2.5 max-md:grid-cols-1"
              >
                <div className="grid min-w-0 [overflow-wrap:anywhere]">
                  <span dir="auto" className="font-medium">
                    {slot.title}
                  </span>
                  <span className="text-xs text-muted-foreground">{slotDetail(slot)}</span>
                  {waits && <span className="text-xs text-warn">{t("stash.unplaced.text")}</span>}
                </div>
                <Select
                  value={slot.entry?.id ?? ""}
                  disabled={busy || !items.data}
                  onValueChange={(entry) => choose(slot, entry === EMPTY ? "" : entry)}
                >
                  <SelectTrigger
                    aria-label={t("stash.slots.itemFor", {
                      title: slot.profile > 0 ? `${slot.title}, ${slot.profile}` : slot.title,
                    })}
                    placeholder={t("stash.slots.notChosen")}
                  />
                  <SelectContent>
                    {slotOptions(slot, items.data ?? []).map((o) => (
                      <SelectItem key={o.id} value={o.id} description={manyKinds ? t(KIND_NAMES[o.kind]) : undefined}>
                        {o.name}
                      </SelectItem>
                    ))}
                    <SelectItem value={EMPTY}>{t("stash.slots.leaveEmpty")}</SelectItem>
                  </SelectContent>
                </Select>
              </li>
            )
          })}
        </ul>
      )}
    </Ask>
  )
}
