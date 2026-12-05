import {
  Button,
  CallList,
  ContactCard,
  ContactList,
  Dialog,
  DialogContent,
  Empty,
  Field,
  IconButton,
  Input,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
  Textarea,
  type ContactSummary,
} from "@popcan/ui"
import { Download, Phone, Plus, RefreshCw, Search, Smartphone, Upload } from "lucide-react"
import { useMemo, useState } from "react"
import {
  contactsCreate,
  contactsDelete,
  contactsDevices,
  contactsGet,
  contactsImport,
  contactsList,
  contactsSync,
  contactsUpdate,
  type ContactInput,
  type ContactItem,
  type ContactValue,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { download } from "../lib/download"
import { pickText, splitLines } from "../lib/files"
import { formText } from "../lib/form"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"

type Tab = "people" | "calls" | "sync"

function keepLabels(lines: string[], old: readonly ContactValue[]): ContactValue[] {
  return lines.map((value) => ({ value, label: old.find((o) => o.value === value)?.label }))
}

function Editor({
  contact,
  open,
  onOpenChange,
  onSaved,
}: {
  contact: ContactItem | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: (id: string) => void
}) {
  const [error, setError] = useState<string>()
  const submit = (form: HTMLFormElement) => {
    const body: ContactInput = {
      name: formText(form, "name").trim(),
      org: formText(form, "org").trim(),
      title: formText(form, "title").trim(),
      phones: keepLabels(splitLines(formText(form, "phones"), 20), contact?.phones ?? []),
      emails: keepLabels(splitLines(formText(form, "emails"), 20), contact?.emails ?? []),
      note: formText(form, "note"),
      addresses: contact?.addresses,
      birthday: contact?.birthday,
      favorite: contact?.favorite,
      given: contact?.given,
      family: contact?.family,
    }
    const save = contact ? contactsUpdate({ id: contact.id }, body) : contactsCreate(body)
    save
      .then((c) => {
        onOpenChange(false)
        onSaved(c.id)
      })
      .catch(() => setError(t("contacts.edit.error")))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={contact ? t("contacts.edit.title") : t("contacts.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit(e.currentTarget)
          }}
        >
          <Field label={t("contacts.field.name")} error={error}>
            <Input name="name" required maxLength={1000} defaultValue={contact?.name} />
          </Field>
          <Field label={t("contacts.field.org")}>
            <Input name="org" maxLength={1000} defaultValue={contact?.org} />
          </Field>
          <Field label={t("contacts.field.title")}>
            <Input name="title" maxLength={1000} defaultValue={contact?.title} />
          </Field>
          <Field label={t("contacts.field.phones")} description={t("contacts.field.onePerLine")}>
            <Textarea name="phones" rows={2} defaultValue={contact?.phones.map((p) => p.value).join("\n")} />
          </Field>
          <Field label={t("contacts.field.emails")} description={t("contacts.field.onePerLine")}>
            <Textarea name="emails" rows={2} defaultValue={contact?.emails.map((p) => p.value).join("\n")} />
          </Field>
          <Field label={t("contacts.field.note")}>
            <Textarea name="note" rows={3} maxLength={4000} defaultValue={contact?.note} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary">
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function People() {
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string>()
  const [more, setMore] = useState<{ q: string; items: ContactItem[]; next?: string }>({ q: "", items: [] })
  const [editing, setEditing] = useState<ContactItem | null | undefined>(undefined)
  const list = useQuery(`contacts:${query}`, () => contactsList({ q: query, limit: 100 }))
  const extra = more.q === query ? more.items : []
  const items = [...(list.data?.items ?? []), ...extra]
  const next = more.q === query && more.items.length ? more.next : list.data?.next
  const current = selected ?? items[0]?.id
  const detail = useQuery(`contact:${current ?? ""}`, () =>
    current ? contactsGet({ id: current }) : Promise.resolve(null),
  )
  const person = detail.data ?? null
  const summaries: ContactSummary[] = items.map((c) => ({
    id: c.id,
    name: c.name,
    detail: c.org || c.phones[0]?.value || c.emails[0]?.value,
    favorite: c.favorite,
  }))
  const reload = () => {
    setMore({ q: "", items: [] })
    list.reload()
    detail.reload()
  }
  const loadMore = () => {
    if (!next) return
    void contactsList({ q: query, cursor: next, limit: 100 }).then((r) =>
      setMore({ q: query, items: [...extra, ...r.items], next: r.next }),
    )
  }
  return (
    <div className="grid h-full min-h-0 grid-cols-[19rem_minmax(0,1fr)]">
      <div className="grid min-h-0 grid-rows-[auto_minmax(0,1fr)] border-e border-border bg-background">
        <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
          <Input
            variant="search"
            aria-label={t("contacts.search")}
            placeholder={t("contacts.searchCount", { count: list.data?.total ?? 0 })}
            start={<Search aria-hidden />}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="flex-1"
          />
          <IconButton label={t("contacts.new.title")} onClick={() => setEditing(null)}>
            <Plus aria-hidden />
          </IconButton>
        </div>
        <div className="min-h-0 overflow-y-auto">
          <ContactList
            {...kitProps.contactList}
            label={t("contacts.list")}
            contacts={summaries}
            selectedId={current}
            onSelect={setSelected}
            state={list.loading && !list.data ? "loading" : list.error && !list.data ? "error" : undefined}
            onRetry={list.reload}
            emptyTitle={query ? t("contacts.empty.match") : t("contacts.empty.title")}
            emptyDescription={query ? t("contacts.empty.matchHint") : t("contacts.empty.description")}
            hasMore={Boolean(next)}
            onLoadMore={loadMore}
            loadMoreLabel={t("app.loadMore")}
          />
        </div>
      </div>
      <div className="min-h-0 overflow-y-auto">
        {person ? (
          <div className="mx-auto grid w-full max-w-140 min-w-0 content-start pb-8">
            <ContactCard
              {...kitProps.contactCard}
              className="pb-0"
              name={person.name}
              seed={person.id}
              organization={[person.title, person.org].filter(Boolean).join(" · ") || undefined}
              phones={person.phones.map((p) => ({
                label: p.label ? t(`contacts.label.${p.label}`) : "",
                value: p.value,
              }))}
              emails={person.emails.map((e) => ({ value: e.value }))}
              devices={person.device ? [{ id: person.device, name: person.device, synced: true }] : []}
              note={person.note || undefined}
              onEmail={(email) => window.open(`mailto:${encodeURIComponent(email)}`)}
              onEdit={() => setEditing(person)}
              onCopyValue={(v) => void navigator.clipboard.writeText(v)}
            />
            <div className="mt-4 flex justify-end px-5.5">
              <Button
                size="sm"
                variant="ghost"
                onClick={() =>
                  void contactsDelete({ id: person.id }).then(() => {
                    setSelected(undefined)
                    reload()
                  })
                }
              >
                {t("common.action.delete")}
              </Button>
            </div>
          </div>
        ) : (
          <div className="grid h-full place-items-center">
            <Empty title={t("contacts.empty.title")} description={t("contacts.empty.description")} />
          </div>
        )}
      </div>
      <Editor
        key={editing === undefined ? "closed" : (editing?.id ?? "new")}
        contact={editing ?? null}
        open={editing !== undefined}
        onOpenChange={(o) => !o && setEditing(undefined)}
        onSaved={(id) => {
          setSelected(id)
          reload()
        }}
      />
    </div>
  )
}

function Calls() {
  return (
    <div className="grid h-full place-items-center p-6">
      <CallList
        {...kitProps.callList}
        label={t("contacts.calls.title")}
        calls={[]}
        emptyTitle={t("contacts.calls.empty")}
        emptyDescription={t("contacts.calls.emptyHint")}
      />
    </div>
  )
}

function SyncTab() {
  const devices = useQuery("contacts-devices", () => contactsDevices())
  const [note, setNote] = useState<string>()
  const run = (p: Promise<unknown>, ok: (v: unknown) => string) =>
    p
      .then((v) => {
        setNote(ok(v))
        devices.reload()
      })
      .catch((e: unknown) =>
        setNote(e instanceof ApiError && e.status === 503 ? t("contacts.sync.unavailable") : t("app.error")),
      )
  return (
    <div className="mx-auto grid w-full max-w-180 min-w-0 content-start gap-4 px-4.5 py-4">
      {note ? (
        <p role="status" className="text-sm text-muted-foreground">
          {note}
        </p>
      ) : null}
      <SettingsGroup title={t("contacts.sync.devices")}>
        {(devices.data?.devices ?? []).map((d) => (
          <SettingsRow
            key={d.device}
            icon={<Smartphone />}
            label={<bdi>{d.device}</bdi>}
            description={t("contacts.count", { count: d.count })}
          />
        ))}
        <SettingsRow
          label={t("contacts.sync.now")}
          description={devices.data?.available ? t("contacts.sync.mirror") : t("contacts.sync.unavailable")}
        >
          <Button
            size="sm"
            disabled={!devices.data?.available}
            onClick={() =>
              void run(contactsSync(), (v) => t("contacts.sync.done", { added: (v as { added: number }).added }))
            }
          >
            <RefreshCw aria-hidden />
            {t("contacts.sync.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("contacts.files.title")}>
        <SettingsRow label={t("contacts.files.import")} description={t("contacts.files.importHint")}>
          <Button
            size="sm"
            onClick={() =>
              void pickText(".vcf,text/vcard", 2 << 20).then((text) => {
                if (text === null) setNote(t("contacts.files.tooLarge"))
                else
                  void run(contactsImport({ vcf: text }), (v) => {
                    const r = v as { added: number; updated: number }
                    return t("contacts.files.imported", { added: r.added, updated: r.updated })
                  })
              })
            }
          >
            <Upload aria-hidden />
            {t("contacts.files.importButton")}
          </Button>
        </SettingsRow>
        <SettingsRow label={t("contacts.files.export")}>
          <Button size="sm" onClick={() => void download("/api/v1/contacts-export", "contacts.vcf")}>
            <Download aria-hidden />
            {t("common.action.download")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
    </div>
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("people")
  const count = useQuery("contacts-count", () => contactsList({ limit: 1 }))
  const tabs = useMemo(
    () => (
      <SegmentedControl aria-label={t("contacts.view")} value={tab} onValueChange={(v) => setTab(v as Tab)}>
        <SegmentedControlItem value="people">{t("contacts.tab.people")}</SegmentedControlItem>
        <SegmentedControlItem value="calls">
          <Phone aria-hidden />
          {t("contacts.tab.calls")}
        </SegmentedControlItem>
        <SegmentedControlItem value="sync">{t("contacts.tab.sync")}</SegmentedControlItem>
      </SegmentedControl>
    ),
    [tab],
  )
  return (
    <PageShell
      section="contacts"
      title={t("contacts.page.title")}
      subtitle={t("contacts.page.subtitle")}
      tabs={tabs}
      status={t("contacts.count", { count: count.data?.total ?? 0 })}
    >
      {tab === "people" ? <People /> : tab === "calls" ? <Calls /> : <SyncTab />}
    </PageShell>
  )
}
