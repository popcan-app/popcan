import {
  AccessMatrix,
  AppIcon,
  Button,
  Checkbox,
  ContactCard,
  ContactList,
  Dialog,
  DialogContent,
  Empty,
  Field,
  IconButton,
  IconTile,
  Input,
  PhoneLayout,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Switch,
  Tag,
  Textarea,
  type AccessCapability,
  type AccessRow,
  type ContactSummary,
  type LevelOption,
} from "@popcan/ui"
import { Bot, Code, Download, Plug, Plus, RefreshCw, Search, TriangleExclamationPoint, Upload } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  contactsApps,
  contactsAudit,
  contactsCreate,
  contactsDelete,
  contactsDuplicates,
  contactsGet,
  contactsImport,
  contactsLabels,
  contactsList,
  contactsMerge,
  contactsPush,
  contactsSync,
  contactsSyncGet,
  contactsSyncSet,
  contactsUpdate,
  contactsVisibilitySet,
  type ContactApps,
  type ContactAuditEntry,
  type ContactInput,
  type ContactItem,
  type ContactSyncStatus,
  type CallRecord,
  type ContactValue,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy } from "../lib/act"
import { ConfirmDelete } from "../lib/confirm-delete"
import { download } from "../lib/download"
import { pickText, splitLines } from "../lib/files"
import { dateTime } from "../lib/format"
import { formText } from "../lib/form"
import { useSettings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { usePhone } from "../shell/phone"
import { CallHistory, lineTagOf, noteText, peerName, useCallLines } from "./call-history"
import {
  answerFromSwitch,
  answerOn,
  callable,
  callNote,
  dialLine,
  type CallFilter,
  type PlacePolicy,
} from "./calls-model"
import {
  accessSetting,
  appRows,
  auditAction,
  cardDevices,
  clientKinds,
  clientSettable,
  conflictRule,
  conflictSetting,
  contactForPeer,
  duplicatesOf,
  joinLabels,
  labelsSetting,
  notReady,
  parseLabels,
  phoneLabelKey,
  primaryPeer,
  readLevel,
  updateApp,
  visibilityInput,
  type AppMode,
  type AppRow,
  type ClientKind,
  type ReadLevel,
  type Tab,
} from "./contacts-model"

const searchIcon = <Search aria-hidden />
const warnIcon = <TriangleExclamationPoint aria-hidden className="size-3.5 shrink-0" />

function keepLabels(lines: string[], old: readonly ContactValue[]): ContactValue[] {
  return lines.map((value) => ({ value, label: old.find((o) => o.value === value)?.label }))
}

function useSyncStatus() {
  return useQuery("contacts-sync", () => contactsSyncGet())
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
      labels: parseLabels(formText(form, "labels")),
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
          <Field label={t("contacts.field.labels")} description={t("contacts.field.commaSeparated")}>
            <Input name="labels" maxLength={3000} defaultValue={joinLabels(contact?.labels ?? [])} />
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

function DuplicateNotice({ other, onMerge }: { other: ContactItem; onMerge: () => void }) {
  return (
    <div className="flex min-w-0 items-center gap-2 rounded-lg bg-warn-soft px-2.5 py-2 text-xs text-warn">
      {warnIcon}
      <span className="min-w-0 flex-1 truncate">
        <bdi>{t("contacts.dup.notice", { name: other.name })}</bdi>
      </span>
      <Button size="sm" onClick={onMerge}>
        {t("inbox.contacts.people.merge")}
      </Button>
    </div>
  )
}

interface CallLines {
  lines: ReturnType<typeof useCallLines>["lines"]
  voice: readonly string[]
  outgoing: string
  toText: boolean
}

export function PeopleTab({ sync, focus, calls }: { sync?: ContactSyncStatus; focus?: string; calls: CallLines }) {
  const phoneLabel = t("shell.section.devices")
  const { dial } = usePhone()
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string>()
  const [open, setOpen] = useState(focus !== undefined)
  const [more, setMore] = useState<{ q: string; items: ContactItem[]; next?: string }>({ q: "", items: [] })
  const [editing, setEditing] = useState<ContactItem | null | undefined>(undefined)
  const [note, setNote] = useState<string>()
  const list = useQuery(`contacts:${query}`, () => contactsList({ q: query, limit: 100 }))
  const dups = useQuery("contacts-duplicates", () => contactsDuplicates())
  const dupOf = useMemo(() => duplicatesOf(dups.data ?? []), [dups.data])
  const extra = more.q === query ? more.items : []
  const items = [...(list.data?.items ?? []), ...extra]
  const next = more.q === query && more.items.length ? more.next : list.data?.next
  const current = selected ?? focus ?? items[0]?.id
  const detail = useQuery(`contact:${current ?? ""}`, () =>
    current ? contactsGet({ id: current }) : Promise.resolve(null),
  )
  const otherId = current ? dupOf.get(current) : undefined
  const other = useQuery(`contact-dup:${otherId ?? ""}`, () =>
    otherId ? contactsGet({ id: otherId }).catch(() => null) : Promise.resolve(null),
  )
  const person = detail.data ?? null
  const summaries: ContactSummary[] = items.map((c) => ({
    id: c.id,
    name: c.name,
    detail: c.org || c.phones[0]?.value || c.emails[0]?.value,
    favorite: c.favorite,
    badge: dupOf.has(c.id) ? (
      <Tag size="sm" tone="warn">
        {t("inbox.contacts.people.duplicate")}
      </Tag>
    ) : undefined,
  }))
  const reload = () => {
    setMore({ q: "", items: [] })
    list.reload()
    detail.reload()
    dups.reload()
  }
  const loadMore = () => {
    if (!next) return
    void contactsList({ q: query, cursor: next, limit: 100 }).then((r) =>
      setMore({ q: query, items: [...extra, ...r.items], next: r.next }),
    )
  }
  const merge = (keep: ContactItem, drop: ContactItem) =>
    void contactsMerge({ keep: keep.id, drop: drop.id })
      .then((m) => {
        setNote(t("contacts.dup.merged", { name: m.name }))
        setSelected(m.id)
        reload()
      })
      .catch(() => setNote(t("contacts.dup.failed")))
  const addToDevice = (id: string) =>
    void contactsPush({ id })
      .then(() => {
        setNote(t("contacts.push.done", { device: phoneLabel }))
        detail.reload()
      })
      .catch(() => setNote(t("contacts.push.failed", { device: phoneLabel })))
  const phones = (person?.phones ?? []).map((p) => {
    const key = phoneLabelKey(p.label ?? "")
    return { label: key ? t(key) : (p.label ?? ""), value: p.value }
  })
  const callLine = dialLine(calls.voice, calls.outgoing)
  const peer = primaryPeer(phones)
  return (
    <>
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={open ? "detail" : "list"}
        onBack={() => setOpen(false)}
        listWidth="19rem"
        listLabel={t("inbox.contacts.people.list.label")}
        detailLabel={t("contacts.detail.label")}
        list={
          <div className="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
            <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
              <Input
                variant="search"
                aria-label={t("inbox.contacts.people.search.label")}
                placeholder={t("inbox.contacts.people.search.placeholder", { count: list.data?.total ?? 0 })}
                start={searchIcon}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                className="flex-1"
              />
              <IconButton label={t("inbox.contacts.people.new")} onClick={() => setEditing(null)}>
                <Plus aria-hidden />
              </IconButton>
            </div>
            <div className="min-h-0 overflow-y-auto">
              <ContactList
                {...kitProps.contactList}
                label={t("inbox.contacts.people.list.label")}
                contacts={summaries}
                selectedId={current}
                onSelect={(id) => {
                  setSelected(id)
                  setOpen(true)
                }}
                state={list.loading && !list.data ? "loading" : list.error && !list.data ? "error" : undefined}
                onRetry={list.reload}
                emptyTitle={query ? t("inbox.contacts.people.empty.title") : t("contacts.empty.title")}
                emptyDescription={
                  query ? t("inbox.contacts.people.empty.description") : t("contacts.empty.description")
                }
                hasMore={Boolean(next)}
                onLoadMore={loadMore}
                loadMoreLabel={t("app.loadMore")}
              />
            </div>
          </div>
        }
        detail={
          person ? (
            <div className="mx-auto grid w-full max-w-140 min-w-0 content-start pb-8">
              {note ? (
                <p role="status" className="px-5.5 pt-3 text-sm text-muted-foreground">
                  {note}
                </p>
              ) : null}
              <ContactCard
                {...kitProps.contactCard}
                className="pb-0"
                name={person.name}
                seed={person.id}
                organization={[person.title, person.org].filter(Boolean).join(" · ") || undefined}
                phones={phones}
                emails={person.emails.map((e) => ({ value: e.value }))}
                devices={cardDevices(sync, person, phoneLabel)}
                note={person.note || undefined}
                notice={
                  other.data && other.data.id === otherId ? (
                    <DuplicateNotice other={other.data} onMerge={() => other.data && merge(person, other.data)} />
                  ) : undefined
                }
                onCall={callLine ? (phone) => void dial(callLine, phone) : undefined}
                onEmail={(email) => window.open(`mailto:${encodeURIComponent(email)}`)}
                onEdit={() => setEditing(person)}
                onCopyValue={(v) => copy(v)}
                onAddToDevice={() => addToDevice(person.id)}
              />
              {peer && !callLine ? (
                <p className="px-5.5 pt-2 text-center text-xs text-muted-foreground">{t("callsp.noVoice")}</p>
              ) : null}
              {person.labels.length > 0 ? (
                <div className="mt-3 flex min-w-0 flex-wrap gap-1.5 px-5.5">
                  {person.labels.map((l) => (
                    <Tag key={l} size="sm">
                      <bdi>{l}</bdi>
                    </Tag>
                  ))}
                </div>
              ) : null}
              <section className="mt-4.5 grid min-w-0 gap-1.5 px-5.5">
                <h2 className="px-1 text-label font-semibold text-muted-foreground">
                  {t("inbox.contacts.people.recentCalls.title")}
                </h2>
                {peer ? (
                  <div className="overflow-hidden rounded-lg border border-border bg-surface">
                    <CallHistory
                      key={peer}
                      label={t("inbox.contacts.people.recentCalls.label", { name: person.name })}
                      peer={peer}
                      lines={calls.lines}
                      voice={calls.voice}
                      outgoing={calls.outgoing}
                      callBack
                      toText={calls.toText}
                      emptyTitle={t("inbox.contacts.people.recentCalls.empty")}
                    />
                  </div>
                ) : (
                  <p className="px-1 text-xs text-muted-foreground">{t("inbox.contacts.people.recentCalls.empty")}</p>
                )}
              </section>
              <div className="mt-4 flex justify-end px-5.5">
                <ConfirmDelete
                  key={person.id}
                  question={t("contacts.deleteQuestion", { name: person.name })}
                  onConfirm={() =>
                    void attempt(() =>
                      contactsDelete({ id: person.id }).then(() => {
                        setSelected(undefined)
                        setOpen(false)
                        reload()
                      }),
                    )
                  }
                />
              </div>
            </div>
          ) : (
            <div className="grid h-full place-items-center">
              <Empty title={t("contacts.empty.title")} description={t("contacts.empty.description")} />
            </div>
          )
        }
      />
      <Editor
        key={editing === undefined ? "closed" : (editing?.id ?? "new")}
        contact={editing ?? null}
        open={editing !== undefined}
        onOpenChange={(o) => !o && setEditing(undefined)}
        onSaved={(id) => {
          setSelected(id)
          setOpen(true)
          reload()
        }}
      />
    </>
  )
}

function CallDialog({
  call,
  calls,
  onClose,
  onOpenContact,
}: {
  call: CallRecord
  calls: CallLines
  onClose: () => void
  onOpenContact: (id: string) => void
}) {
  const { dial } = usePhone()
  const [error, setError] = useState<string>()
  const name = peerName(call)
  const line = dialLine(calls.voice, call.line, calls.outgoing)
  const canCall = line !== undefined && callable(call.peer)
  const note = noteText(callNote(call))
  const add = () => {
    setError(undefined)
    contactsCreate({ name: call.peer, phones: [{ value: call.peer }] })
      .then((c) => onOpenContact(c.id))
      .catch(() => setError(t("callsp.error")))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={name}>
        <div className="grid min-w-0 gap-3">
          <SettingsGroup>
            <SettingsRow label={t("callsp.call.number")}>
              <span dir="ltr" className="min-w-0 truncate font-mono text-sm tabular-nums">
                {call.peer === "anonymous" ? t("callsp.anonymous") : call.peer}
              </span>
            </SettingsRow>
            <SettingsRow label={t("callsp.call.when")}>
              <span className="text-sm tabular-nums">{dateTime(call.at)}</span>
            </SettingsRow>
            <SettingsRow label={t("callsp.call.line")}>{lineTagOf(calls.lines, call.line)}</SettingsRow>
            {note ? (
              <SettingsRow label={t("callsp.call.note")}>
                <span className="min-w-0 text-sm">{note}</span>
              </SettingsRow>
            ) : null}
          </SettingsGroup>
          {error ? <p className="text-sm text-danger">{error}</p> : null}
          <div className="flex flex-wrap justify-end gap-2">
            {call.peer !== "anonymous" ? <Button onClick={add}>{t("inbox.calls.thread.addContact")}</Button> : null}
            <Button
              variant="primary"
              disabled={!canCall}
              title={line ? undefined : t("callsp.noVoice")}
              onClick={() => {
                if (line) void dial(line, call.peer)
                onClose()
              }}
            >
              {t("ui.contactCard.call")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function CallsTab({
  calls,
  missed,
  onOpenContact,
}: {
  calls: CallLines
  missed: number
  onOpenContact: (id: string) => void
}) {
  const settings = useSettings()
  const [filter, setFilter] = useState<CallFilter>("all")
  const [shown, setShown] = useState<CallRecord>()
  const [error, setError] = useState<string>()
  const put = (key: string, v: string) => {
    setError(undefined)
    settings.put(key, v).catch(() => setError(t("callsp.error")))
  }
  const select = (c: CallRecord) => {
    if (!c.name) {
      setShown(c)
      return
    }
    contactsList({ q: c.name, limit: 20 })
      .then((r) => {
        const id = contactForPeer(r.items, c.peer)
        if (id) onOpenContact(id)
        else setShown(c)
      })
      .catch(() => setShown(c))
  }
  const place = settings.get("calls.agentsCall")
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <div className="-mb-2.5 flex min-w-0 flex-wrap items-center gap-2.5">
        <SegmentedControl
          aria-label={t("inbox.contacts.calls.filter.label")}
          value={filter}
          onValueChange={(v) => setFilter(v as CallFilter)}
        >
          <SegmentedControlItem value="all">{t("inbox.calls.agents.answer.all")}</SegmentedControlItem>
          <SegmentedControlItem value="missed">{t("inbox.contacts.calls.filter.missed")}</SegmentedControlItem>
          <SegmentedControlItem value="agent">{t("inbox.contacts.calls.filter.agent")}</SegmentedControlItem>
          <SegmentedControlItem value="blocked">{t("inbox.contacts.calls.filter.blocked")}</SegmentedControlItem>
        </SegmentedControl>
        <span className="ms-auto text-xs text-muted-foreground tabular-nums">
          {t("inbox.contacts.calls.missedToday", { count: missed })}
        </span>
      </div>
      <div className="overflow-hidden rounded-lg border border-border bg-surface">
        <CallHistory
          key={filter}
          label={t("inbox.contacts.calls.list.label")}
          filter={filter}
          lines={calls.lines}
          voice={calls.voice}
          outgoing={calls.outgoing}
          searchable
          toText={calls.toText}
          onSelect={select}
          emptyTitle={t("inbox.contacts.calls.empty.title")}
          emptyDescription={t("inbox.contacts.calls.empty.description")}
        />
      </div>
      {error ? <p className="text-sm text-danger">{error}</p> : null}
      <SettingsGroup title={t("inbox.contacts.screening.title")}>
        <SettingsRow label={t("inbox.contacts.screening.answer.label")} description={t("callsp.agents.later")}>
          <Switch
            aria-label={t("inbox.contacts.screening.answer.label")}
            checked={answerOn(settings.get("calls.agentsAnswer"))}
            onCheckedChange={(v) => put("calls.agentsAnswer", answerFromSwitch(v))}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.contacts.screening.spam")} description={t("numbersp.spam.description")}>
          <Switch
            aria-label={t("inbox.contacts.screening.spam")}
            checked={settings.get("numbers.blockSpam") === "true"}
            onCheckedChange={(v) => put("numbers.blockSpam", String(v))}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.contacts.screening.place.label")} description={t("callsp.agents.later")}>
          <SettingsSelect
            label={t("inbox.contacts.screening.place.label")}
            value={(["never", "ask", "contacts"] as PlacePolicy[]).find((p) => p === place) ?? "never"}
            options={[
              { value: "never", label: t("inbox.contacts.screening.place.never") },
              { value: "ask", label: t("inbox.contacts.screening.place.ask") },
              { value: "contacts", label: t("inbox.contacts.screening.place.saved") },
            ]}
            onValueChange={(v) => put("calls.agentsCall", v)}
          />
        </SettingsRow>
      </SettingsGroup>
      {shown ? (
        <CallDialog call={shown} calls={calls} onClose={() => setShown(undefined)} onOpenContact={onOpenContact} />
      ) : null}
    </div>
  )
}

type Level = ReadLevel | AppMode

const clientIcons: Record<ClientKind, ReactNode> = {
  agent: <IconTile icon={<Bot />} tone="agent" />,
  token: <IconTile icon={<Plug />} tone="primary" />,
  task: <IconTile icon={<Code />} />,
}

function levelOptions() {
  const none: LevelOption<Level> = { value: "none", label: t("inbox.contacts.access.level.none"), tone: "neutral" }
  const notYet: LevelOption<Level> = { value: "none", label: t("contacts.access.notAvailable"), tone: "neutral" }
  return {
    client: [
      none,
      { value: "some", label: t("contacts.access.level.some"), tone: "primary" },
      { value: "all", label: t("contacts.access.level.all"), tone: "agent" },
    ] satisfies LevelOption<Level>[],
    app: [
      { value: "all", label: t("contacts.access.level.allApp"), tone: "ok" },
      { value: "some", label: t("contacts.access.level.someApp"), tone: "primary" },
      none,
    ] satisfies LevelOption<Level>[],
    notYet: [notYet],
  }
}

function capabilities(levels: LevelOption<Level>[], notYet: LevelOption<Level>[]): AccessCapability<Level>[] {
  return [
    { id: "contacts", label: t("inbox.contacts.access.cap.contacts"), levels },
    { id: "calls", label: t("inbox.contacts.access.cap.callLog"), levels: notYet },
    { id: "place", label: t("inbox.contacts.access.cap.placeCalls"), levels: notYet },
  ]
}

const clientNames: Record<ClientKind, MessageKey> = {
  agent: "inbox.contacts.access.client.builtIn.name",
  token: "contacts.access.client.token.name",
  task: "inbox.contacts.access.client.skills.name",
}

function Picker({
  row,
  onClose,
  onSaved,
}: {
  row: AppRow
  onClose: () => void
  onSaved: (groups: string[], contacts: string[]) => void
}) {
  const labels = useQuery("contacts-labels", () => contactsLabels())
  const [groups, setGroups] = useState<string[]>(row.app.groups)
  const [favorites, setFavorites] = useState(false)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    const ids = [...row.app.contacts]
    if (favorites) {
      let cursor: string | undefined
      for (let i = 0; i < 50; i++) {
        const page = await contactsList({ favorites: true, limit: 200, cursor })
        ids.push(...page.items.map((c) => c.id))
        cursor = page.next
        if (!cursor) break
      }
    }
    onSaved(groups, ids)
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("contacts.pick.title", { app: row.app.label })}
        description={t("contacts.pick.description", { device: t("shell.section.devices") })}
      >
        <div className="grid gap-3">
          <SettingsGroup title={t("contacts.pick.labels")}>
            {(labels.data ?? []).length === 0 ? (
              <SettingsRow label={t("contacts.pick.noLabels")} />
            ) : (
              (labels.data ?? []).map((l) => (
                <SettingsRow key={l} label={<bdi>{l}</bdi>}>
                  <Checkbox
                    aria-label={l}
                    checked={groups.includes(l)}
                    onCheckedChange={(c) => setGroups((g) => (c === true ? [...g, l] : g.filter((x) => x !== l)))}
                  />
                </SettingsRow>
              ))
            )}
            <SettingsRow label={t("contacts.pick.favorites")} description={t("contacts.pick.favoritesHint")}>
              <Checkbox
                aria-label={t("contacts.pick.favorites")}
                checked={favorites}
                onCheckedChange={(c) => setFavorites(c === true)}
              />
            </SettingsRow>
          </SettingsGroup>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="button" variant="primary" disabled={busy} onClick={() => void save()}>
              {t("common.action.save")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function useApps(enabled: boolean) {
  const q = useQuery(`contacts-apps:${enabled ? "on" : "off"}`, () =>
    enabled
      ? contactsApps().catch((): ContactApps => ({ supported: false, ready: false, apps: [] }))
      : Promise.resolve<ContactApps>({ supported: false, ready: false, apps: [] }),
  )
  const [local, setLocal] = useState<{ key: unknown; apps?: ContactApps }>({ key: undefined })
  const apps = local.key === q.data ? local.apps : q.data
  return { apps, set: (next: ContactApps) => setLocal({ key: q.data, apps: next }), reload: q.reload }
}

function auditText(e: ContactAuditEntry): string {
  const phoneLabel = t("shell.section.devices")
  const who =
    e.kind === "owner"
      ? t("contacts.audit.owner")
      : e.kind === "agent"
        ? t("contacts.audit.agent")
        : e.kind === "task"
          ? t("contacts.audit.task", { id: e.actor ?? "" })
          : t("contacts.audit.token", { id: e.actor ?? "" })
  const a = auditAction({ action: e.action, target: e.target ?? "" })
  const what =
    a.kind === "read"
      ? t(`contacts.audit.read.${a.what}`, { count: e.count, target: e.target ?? "" })
      : a.kind === "visibility"
        ? t("contacts.audit.visibility", {
            pkg: a.pkg,
            device: phoneLabel,
            mode:
              a.mode === "all"
                ? t("contacts.access.level.allApp")
                : a.mode === "some"
                  ? t("contacts.access.level.someApp")
                  : t("inbox.contacts.access.level.none"),
          })
        : a.kind === "merge"
          ? t("contacts.audit.merge", { keep: a.keep, drop: a.drop })
          : t("contacts.audit.other", { action: e.action })
  return `${who} · ${what}`
}

function AuditLog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [before, setBefore] = useState(0)
  const q = useQuery(`contacts-audit:${open ? before : "closed"}`, () =>
    open ? contactsAudit({ before, limit: 100 }) : Promise.resolve(null),
  )
  const items = q.data?.items ?? []
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("contacts.audit.title")}
        description={t("inbox.contacts.log.description")}
      >
        {items.length === 0 ? (
          <Empty title={t("contacts.audit.empty")} />
        ) : (
          <ol className="grid max-h-120 min-w-0 divide-y divide-border overflow-y-auto rounded-lg border border-border">
            {items.map((e) => (
              <li key={e.id} className="grid min-w-0 gap-0.5 px-3 py-2 text-sm">
                <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                  {auditText(e)}
                </span>
                <span className="text-xs text-muted-foreground tabular-nums">{dateTime(e.at)}</span>
              </li>
            ))}
          </ol>
        )}
        <div className="flex justify-end gap-2">
          {before !== 0 ? (
            <Button size="sm" onClick={() => setBefore(0)}>
              {t("common.action.back")}
            </Button>
          ) : null}
          {q.data?.next ? (
            <Button size="sm" onClick={() => setBefore(q.data?.next ?? 0)}>
              {t("app.loadMore")}
            </Button>
          ) : null}
        </div>
      </DialogContent>
    </Dialog>
  )
}

function AccessTab({ sync: status, reload }: { sync?: ContactSyncStatus; reload: () => void }) {
  const settings = useSettings()
  const [note, setNote] = useState<string>()
  const [picking, setPicking] = useState<AppRow>()
  const [audit, setAudit] = useState(false)
  const phoneLabel = t("shell.section.devices")
  const canVisibility = Boolean(status?.visibility && status?.connected)
  const available = Boolean(status?.available)
  const { apps, set: setApps, reload: reloadApps } = useApps(canVisibility)
  const opts = levelOptions()
  const rows = appRows(apps)
  const byId = new Map(rows.map((r) => [r.id, r]))
  const clientRows: AccessRow<Level>[] = clientKinds.map((k) => ({
    id: k,
    name: t(clientNames[k]),
    description: clientSettable(k) ? t("contacts.access.client.token.description") : t("contacts.access.client.notYet"),
    icon: clientIcons[k],
    levels: {
      contacts: clientSettable(k) ? readLevel(settings.get(accessSetting(k))) : "none",
      calls: "none",
      place: "none",
    },
    disabled: !settings.ready || !clientSettable(k),
  }))
  const appMatrixRows: AccessRow<Level>[] = rows.map((r) => ({
    id: r.id,
    name: r.app.label,
    description:
      r.app.mode === "some"
        ? t("contacts.access.apps.chosen", {
            device: phoneLabel,
            labels: r.app.groups.length,
            contacts: r.app.contacts.length,
          })
        : r.app.visible !== undefined && r.app.mode !== "all"
          ? t("contacts.access.apps.visible", { device: phoneLabel, count: r.app.visible })
          : phoneLabel,
    icon: <AppIcon name={r.app.label} />,
    levels: { contacts: r.app.mode, calls: "none", place: "none" },
  }))
  const setVisibility = (row: AppRow, mode: AppMode, groups: string[] = [], ids: string[] = []) =>
    void contactsVisibilitySet({ package: row.app.package }, visibilityInput(mode, groups, ids))
      .then((next) => {
        if (apps) setApps(updateApp(apps, next))
        setNote(undefined)
      })
      .catch(() => setNote(t("contacts.access.apps.failed")))
  const runSync = () =>
    void contactsSync()
      .then((r) => {
        setNote(t("contacts.sync.done", { added: r.added, updated: r.updated, pushed: r.pushed }))
        reload()
      })
      .catch((e: unknown) =>
        setNote(e instanceof ApiError && e.status === 503 ? t("contacts.sync.unavailable") : t("app.error")),
      )
  const rule = conflictRule(settings.get(conflictSetting))
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <p className="text-sm text-muted-foreground">{t("inbox.contacts.access.intro")}</p>
      {note ? (
        <p role="status" className="text-sm text-muted-foreground">
          {note}
        </p>
      ) : null}
      <section className="grid min-w-0 gap-1.5">
        <h2 className="px-1 text-label font-semibold text-muted-foreground">
          {t("inbox.contacts.access.clients.title")}
        </h2>
        <AccessMatrix
          {...kitProps.accessMatrix}
          label={t("inbox.contacts.access.clients.title")}
          capabilities={capabilities(opts.client, opts.notYet)}
          rows={clientRows}
          onLevelChange={(rowId, capId, level) => {
            if (capId !== "contacts" || !clientSettable(rowId)) return
            void settings.put(accessSetting(rowId), level)
          }}
        />
        <SettingsGroup>
          <SettingsRow label={t("contacts.access.labels.label")} description={t("contacts.access.labels.description")}>
            <Input
              key={settings.get(labelsSetting)}
              aria-label={t("contacts.access.labels.label")}
              defaultValue={settings.get(labelsSetting)}
              maxLength={3000}
              disabled={!settings.ready}
              onBlur={(e) => {
                const v = joinLabels(parseLabels(e.target.value))
                if (v !== settings.get(labelsSetting)) void settings.put(labelsSetting, v)
              }}
            />
          </SettingsRow>
        </SettingsGroup>
      </section>
      <section className="grid min-w-0 gap-1.5">
        <div className="flex min-w-0 flex-wrap items-center gap-2 ps-1">
          <h2 className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">
            {t("inbox.contacts.access.apps.title")}
          </h2>
        </div>
        {notReady(apps) ? (
          <p role="status" className="px-1 text-xs text-warn">
            {t("contacts.access.apps.notReady")}
          </p>
        ) : null}
        <AccessMatrix
          {...kitProps.accessMatrix}
          label={t("inbox.contacts.access.apps.title")}
          capabilities={capabilities(opts.app, opts.notYet)}
          rows={appMatrixRows}
          empty={canVisibility ? t("inbox.contacts.access.apps.empty") : t("contacts.access.apps.unsupported")}
          onLevelChange={(rowId, capId, level) => {
            const row = byId.get(rowId)
            if (capId !== "contacts" || !row) return
            if (level === "some") setPicking(row)
            else setVisibility(row, level)
          }}
        />
      </section>
      <SettingsGroup title={t("inbox.contacts.sync.title")}>
        {!status ? (
          <SettingsRow label={t("contacts.sync.noDevices")} />
        ) : (
          <SettingsRow
            label={<bdi>{phoneLabel}</bdi>}
            description={
              !status.supported
                ? t("contacts.sync.unsupported")
                : status.error
                  ? t("contacts.sync.failed", { code: status.error })
                  : status.syncedAt
                    ? t("contacts.sync.lastAt", { count: status.count, at: dateTime(status.syncedAt) })
                    : status.connected
                      ? status.enabled
                        ? t("inbox.contacts.sync.shared")
                        : t("inbox.contacts.sync.own")
                      : t("contacts.sync.offline")
            }
          >
            <Switch
              aria-label={t("inbox.contacts.sync.toggle", { device: phoneLabel })}
              checked={status.supported && status.enabled}
              disabled={!status.supported}
              onCheckedChange={(on) => void attempt(() => contactsSyncSet({ enabled: on }).then(reload))}
            />
          </SettingsRow>
        )}
        <SettingsRow label={t("inbox.contacts.sync.conflict.label")}>
          <SettingsSelect
            label={t("inbox.contacts.sync.conflict.aria")}
            value={rule}
            disabled={!settings.ready}
            options={[
              { value: "popcan", label: t("contacts.sync.conflict.popcan") },
              { value: "newest", label: t("inbox.contacts.sync.conflict.newest") },
              { value: "device", label: t("contacts.sync.conflict.devices") },
            ]}
            onValueChange={(v) => void settings.put(conflictSetting, conflictRule(v))}
          />
        </SettingsRow>
        <SettingsRow
          label={t("contacts.sync.now")}
          description={available ? t("contacts.sync.nowHint") : t("contacts.sync.unavailable")}
        >
          <Button size="sm" disabled={!available} onClick={runSync}>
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
                  void contactsImport({ vcf: text })
                    .then((r) => setNote(t("contacts.files.imported", { added: r.added, updated: r.updated })))
                    .catch(() => setNote(t("app.error")))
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
      <SettingsGroup title={t("inbox.contacts.log.title")}>
        <SettingsRow label={t("inbox.contacts.log.label")} description={t("inbox.contacts.log.description")}>
          <Button size="sm" onClick={() => setAudit(true)}>
            {t("inbox.contacts.log.open")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      {picking ? (
        <Picker
          key={picking.id}
          row={picking}
          onClose={() => setPicking(undefined)}
          onSaved={(groups, ids) => {
            setVisibility(picking, "some", groups, ids)
            setPicking(undefined)
            reloadApps()
          }}
        />
      ) : null}
      <AuditLog open={audit} onOpenChange={setAudit} />
    </div>
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("people")
  const [focus, setFocus] = useState<string>()
  const callLines = useCallLines()
  const settings = useSettings()
  const calls: CallLines = {
    lines: callLines.lines,
    voice: callLines.voice,
    outgoing: settings.get("calls.outgoingLine"),
    toText: callLines.toText,
  }
  const openContact = (id: string) => {
    setFocus(id)
    setTab("people")
  }
  const count = useQuery("contacts-count", () => contactsList({ limit: 1 }))
  const syncStatus = useSyncStatus()
  const sync = syncStatus.data
  const tabs = useMemo(
    () => (
      <SegmentedControl aria-label={t("inbox.contacts.tabs.label")} value={tab} onValueChange={(v) => setTab(v as Tab)}>
        <SegmentedControlItem value="people">{t("inbox.contacts.tabs.people")}</SegmentedControlItem>
        <SegmentedControlItem value="calls">{t("inbox.contacts.tabs.calls")}</SegmentedControlItem>
        <SegmentedControlItem value="access">{t("inbox.contacts.tabs.access")}</SegmentedControlItem>
      </SegmentedControl>
    ),
    [tab],
  )
  return (
    <PageShell
      section="contacts"
      title={t("inbox.contacts.title")}
      subtitle={t("inbox.contacts.subtitle")}
      tabs={tabs}
      status={t("inbox.contacts.status", {
        contacts: count.data?.total ?? 0,
        calls: 0,
      })}
    >
      {tab === "people" ? (
        <PeopleTab key={focus ?? "people"} sync={sync} focus={focus} calls={calls} />
      ) : tab === "calls" ? (
        <CallsTab calls={calls} missed={callLines.missed} onOpenContact={openContact} />
      ) : (
        <AccessTab sync={sync} reload={syncStatus.reload} />
      )}
    </PageShell>
  )
}
