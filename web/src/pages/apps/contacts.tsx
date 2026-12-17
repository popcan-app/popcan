import { AppAccessRow, Button, Checkbox, Dialog, DialogContent, Input, LoadError } from "@popcan/ui"
import { Search } from "lucide-react"
import { useState } from "react"
import {
  contactsList,
  devicesAppsContacts,
  devicesAppsContactsSet,
  type DeviceAppContactsInput,
} from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useQuery } from "../../lib/use-query"
import { errorText } from "../apps-model"

type Mode = DeviceAppContactsInput["mode"]

const MODES: readonly (readonly [Mode, MessageKey])[] = [
  ["everyone", "apps.extras.contacts.everyone"],
  ["favorites", "apps.extras.contacts.favourites"],
  ["pick", "apps.gets.contactsPick"],
  ["none", "apps.extras.contacts.none"],
]

function isMode(v: string): v is Mode {
  return MODES.some(([m]) => m === v)
}

function PickContacts({
  initial,
  onClose,
  onSave,
}: {
  initial: readonly string[]
  onClose: () => void
  onSave: (ids: string[]) => void
}) {
  const [query, setQuery] = useState("")
  const [chosen, setChosen] = useState<ReadonlySet<string>>(() => new Set(initial))
  const list = useQuery(`apps-contacts-pick:${query}`, () => contactsList({ q: query.trim(), limit: 200 }))
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("apps.extras.contacts.label")}
        description={t("apps.extras.contacts.description")}
        footer={
          <Button variant="primary" onClick={() => onSave([...chosen])}>
            {t("common.action.save")}
          </Button>
        }
      >
        <div className="grid min-w-0 gap-2">
          <Input
            type="search"
            variant="search"
            aria-label={t("apps.contacts.find")}
            placeholder={t("apps.contacts.find")}
            value={query}
            maxLength={100}
            onChange={(e) => setQuery(e.target.value)}
            start={<Search aria-hidden />}
          />
          {list.error && !list.data ? <LoadError {...kitProps.loadError} onRetry={list.reload} /> : null}
          <div className="grid max-h-80 min-w-0 gap-1 overflow-y-auto">
            {(list.data?.items ?? []).map((c) => (
              <label key={c.id} className="flex min-w-0 items-center gap-2 rounded-md px-1.5 py-1 text-sm">
                <Checkbox
                  checked={chosen.has(c.id)}
                  onCheckedChange={(v) => {
                    const next = new Set(chosen)
                    if (v === true) next.add(c.id)
                    else next.delete(c.id)
                    setChosen(next)
                  }}
                />
                <bdi className="min-w-0 truncate">{c.name}</bdi>
              </label>
            ))}
            {list.data && list.data.items.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("apps.contacts.empty")}</p>
            ) : null}
          </div>
          <p className="text-xs text-muted-foreground tabular-nums">
            {t("apps.contacts.chosen", { count: chosen.size })}
          </p>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function ContactsRow({ pkg, supported, lost }: { pkg: string; supported: boolean; lost: string | undefined }) {
  const contacts = useQuery(`apps-contacts:${pkg}:${supported}`, () =>
    supported ? devicesAppsContacts({ package: pkg }) : Promise.resolve(undefined),
  )
  const [picking, setPicking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const set = (body: DeviceAppContactsInput) => {
    setError(undefined)
    setBusy(true)
    devicesAppsContactsSet({ package: pkg }, body)
      .then(contacts.reload)
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  const mode = contacts.data?.mode
  const picked = contacts.data?.contacts ?? []
  return (
    <>
      <AppAccessRow
        {...kitProps.appAccessRow}
        label={t("apps.extras.contacts.label")}
        description={t("apps.extras.contacts.description")}
        options={MODES.map(([value, label]) => ({
          value,
          label: value === "pick" && mode === "pick" ? t("apps.contacts.picked", { count: picked.length }) : t(label),
        }))}
        value={mode}
        onValueChange={(v) => {
          if (!isMode(v)) return
          if (v === "pick") setPicking(true)
          else set({ mode: v })
        }}
        pending={busy}
        disabledReason={lost ?? (supported ? undefined : t("apps.contacts.unsupported"))}
        error={error ?? (contacts.error && !contacts.data ? errorText(contacts.error) : undefined)}
      />
      {mode === "pick" && !lost ? (
        <div className="pb-2.5">
          <Button size="sm" onClick={() => setPicking(true)}>
            {t("apps.contacts.edit")}
          </Button>
        </div>
      ) : null}
      {picking ? (
        <PickContacts
          initial={picked}
          onClose={() => setPicking(false)}
          onSave={(ids) => {
            setPicking(false)
            set({ mode: "pick", contacts: ids })
          }}
        />
      ) : null}
    </>
  )
}
