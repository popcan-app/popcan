import {
  ActorTag,
  BindingChips,
  Button,
  ChangeHistory,
  Chip,
  CodeBlock,
  CopyButton,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  Empty,
  Field,
  Input,
  KeyValueList,
  KeyValueRow,
  LoadError,
  MoreMenu,
  OtpCode,
  Panel,
  PhoneLayout,
  RadioGroup,
  RadioGroupItem,
  SecretValue,
  Tag,
  Textarea,
  VaultKindIcon,
  VaultRow,
  type ActorKind,
  type BindingItem,
  type ChangeHistoryItem,
  type ChangeKind,
  type Persona,
} from "@popcan/ui"
import {
  Copy,
  Fingerprint,
  History,
  MoreHorizontal,
  Plus,
  Search,
  Settings2,
  ShieldCheck,
  Trash2,
  Upload,
} from "lucide-react"
import { useMemo, useState } from "react"
import {
  stashDelete,
  stashDuplicate,
  stashGet,
  stashImport,
  stashList,
  stashOtp,
  stashReveal,
  stashUpdate,
  type StashEntry,
  type StashOTP,
  type StashSecret,
} from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { attempt, copy, errorText } from "../../lib/act"
import { formText } from "../../lib/form"
import { dateTime } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { navigate } from "../../lib/router"
import type { RouteProps } from "../../routes"
import { PageShell } from "../../shell/page-shell"
import { kitProps } from "../../i18n/kit.gen"
import { type EntryChange, fromPersona, filterQuery, isStale, saver, shownKind } from "./vault-model"
import { DeletedButton } from "./vault-deleted"
import { SlotsButton } from "./vault-slots"
import { CardGroups, Group, NewEntry, PersonaGroups } from "./vault-parts"

const moreIcon = <MoreHorizontal aria-hidden />

type Filter = Parameters<typeof filterQuery>[0]

const FILTERS: readonly [Filter, MessageKey][] = [
  ["all", "common.filter.all"],
  ["password", "stash.filter.passwords"],
  ["otp", "stash.filter.otp"],
  ["passkey", "stash.filter.passkeys"],
  ["key", "stash.filter.keys"],
  ["note", "stash.filter.notes"],
  ["persona", "stash.filter.personas"],
  ["card", "stash.filter.cards"],
]

const changeKinds: Record<string, ChangeKind> = {
  create: "create",
  import: "create",
  value: "value",
  read: "read",
  reveal: "read",
  edit: "other",
}

function actorKind(k: string): ActorKind {
  return (["you", "agent", "mcp", "skill", "task"] as const).find((a) => a === k) ?? "agent"
}

function useSecret(id: string) {
  const [secret, setSecret] = useState<StashSecret>()
  const [otp, setOtp] = useState<StashOTP>()
  const reveal = () => void attempt(async () => setSecret(await stashReveal({ id })))
  const code = () => void attempt(async () => setOtp(await stashOtp({ id })))
  return { secret, otp, reveal, code, hide: () => setSecret(undefined) }
}

function ValueGroup({ entry, s }: { entry: StashEntry; s: ReturnType<typeof useSecret> }) {
  const now = useNow(1000)
  const secret = (
    <SecretValue
      {...kitProps.secretValue}
      label={entry.kind === "login" ? t("stash.value.password") : t("stash.value.value")}
      value={s.secret?.value ?? "••••••••"}
      revealed={s.secret !== undefined}
      onRevealedChange={(r) => (r ? s.reveal() : s.hide())}
      onCopy={s.secret ? copy : undefined}
      maskLength={14}
      copyLabel={t("stash.copy.value")}
      align="end"
    />
  )
  const code =
    s.otp && now < (s.otp.issuedAt + s.otp.period) * 1000 ? (
      <OtpCode
        {...kitProps.otpCode}
        code={s.otp.code}
        now={now}
        issuedAt={s.otp.issuedAt * 1000}
        period={s.otp.period}
        onCopy={copy}
      />
    ) : (
      <Button size="sm" onClick={s.code}>
        {t("stash.otp.show")}
      </Button>
    )
  return (
    <Group title={t("stash.value.title")}>
      <KeyValueList>
        {entry.username ? <KeyValueRow label={t("stash.value.username")} value={entry.username} mono /> : null}
        {entry.kind !== "login" ? (
          <KeyValueRow label={t("stash.value.value")} value={secret} />
        ) : entry.password ? (
          <KeyValueRow label={t("stash.value.password")} value={secret} />
        ) : null}
        {entry.code ? <KeyValueRow label={t("stash.value.code")} value={code} /> : null}
        {entry.keys.map((k) => (
          <KeyValueRow
            key={k.id}
            label={t("stash.value.passkey")}
            value={
              <Tag>
                <Fingerprint aria-hidden />
                <bdi className="min-w-0 truncate">{k.username ? `${k.site} · ${k.username}` : k.site}</bdi>
              </Tag>
            }
          />
        ))}
        {entry.ref ? <KeyValueRow label={t("stash.ref.label")} value={entry.ref} mono /> : null}
        {entry.codeRef ? <KeyValueRow label={t("stash.ref.label")} value={entry.codeRef} mono /> : null}
        {s.secret && !s.secret.resolved ? (
          <KeyValueRow label="" value={<span className="text-danger">{t("stash.ref.unresolved")}</span>} />
        ) : null}
      </KeyValueList>
    </Group>
  )
}

const ACCESS = [
  ["me", "stash.readers.never"],
  ["ask", "stash.readers.ask"],
  ["all", "stash.readers.always"],
] as const

function AccessGroup({ entry, onSave }: { entry: StashEntry; onSave: (change: EntryChange) => void }) {
  return (
    <Group title={t("stash.readers.title")}>
      <Panel padding="none" className="overflow-hidden">
        <RadioGroup
          variant="row"
          value={entry.access}
          onValueChange={(v) => {
            const access = ACCESS.find(([a]) => a === v)?.[0]
            if (access) onSave(() => ({ access }))
          }}
          aria-label={t("stash.readers.title")}
        >
          {ACCESS.map(([value, label]) => (
            <RadioGroupItem key={value} value={value} label={t(label)} />
          ))}
        </RadioGroup>
      </Panel>
    </Group>
  )
}

function Detail({
  entry,
  onChanged,
  onFailed,
  onDeleted,
  onDuplicated,
  onShowUsage,
}: {
  entry: StashEntry
  onChanged: () => void
  onFailed: (e: unknown) => void
  onDeleted: () => void
  onDuplicated: (id: string) => void
  onShowUsage: () => void
}) {
  const s = useSecret(entry.id)
  const now = useNow(60_000)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [personaEdit, setPersonaEdit] = useState(false)
  const [draft, setDraft] = useState<Persona | null>(null)
  const startEdit = () => {
    if (entry.kind !== "persona") return setEditing(true)
    s.reveal()
    setPersonaEdit(true)
  }
  const finishPersona = () => {
    const source = s.secret?.persona ?? entry.persona
    if (draft) save(() => ({ persona: fromPersona(draft, source) }))
    setDraft(null)
    setPersonaEdit(false)
  }
  const [note, setNote] = useState(entry.note)
  const [site, setSite] = useState("")
  const [put] = useState(() => saver(entry, (body) => stashUpdate({ id: entry.id }, body)))
  const save = (change: EntryChange) => void put(change).then(onChanged, onFailed)
  const bindings: BindingItem[] = [
    ...entry.sites.map((x): BindingItem => ({ id: `site-${x}`, kind: "site", label: x, removable: true })),
    ...entry.apps.map((x): BindingItem => ({ id: `app-${x}`, kind: "app", label: x, removable: true })),
  ]
  return (
    <div className="grid min-w-0 gap-3.5 px-4.5 py-4">
      <div className="flex min-w-0 items-center gap-3">
        <VaultKindIcon kind={shownKind(entry)} size="lg" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2 className="text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]" dir="auto">
            {entry.name}
          </h2>
          <div className="flex min-w-0 flex-wrap items-center gap-1 text-sm text-muted-foreground">
            <span>{t(`stash.kind.${shownKind(entry)}`)}</span>
            <span aria-hidden>·</span>
            <span className="tabular-nums">{t("stash.detail.edited", { time: dateTime(entry.updatedAt) })}</span>
            <ActorTag actor={actorKind(entry.by.kind)} detail={entry.by.name || undefined} />
          </div>
        </div>
        {personaEdit ? (
          <Button variant="primary" onClick={finishPersona}>
            {t("common.action.done")}
          </Button>
        ) : null}
        <MoreMenu label={t("common.action.more")} icon={moreIcon} variant="quiet" size="md">
          <DropdownMenuItem onSelect={startEdit}>
            <Settings2 aria-hidden />
            {t("common.action.edit")}
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => void attempt(() => stashDuplicate({ id: entry.id }).then((r) => onDuplicated(r.id)))}
          >
            <Copy aria-hidden />
            {t("stash.menu.duplicate")}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={onShowUsage}>
            <History aria-hidden />
            {t("stash.menu.showUsage")}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem tone="danger" onSelect={() => setDeleting(true)}>
            <Trash2 aria-hidden />
            {t("common.action.delete")}
          </DropdownMenuItem>
        </MoreMenu>
      </div>
      {entry.kind === "persona" ? (
        <PersonaGroups
          entry={entry}
          secret={s.secret}
          editing={personaEdit}
          draft={draft}
          onDraft={setDraft}
          onReveal={s.reveal}
          onSave={save}
        />
      ) : entry.kind === "card" ? (
        <CardGroups entry={entry} secret={s.secret} now={now} onReveal={s.reveal} onHide={s.hide} />
      ) : (
        <ValueGroup entry={entry} s={s} />
      )}
      <AccessGroup entry={entry} onSave={save} />
      <Group title={t("stash.script.title")}>
        <KeyValueList>
          <KeyValueRow
            label={t("stash.script.slug")}
            value={
              <span className="flex min-w-0 items-center justify-end gap-1">
                <code className="min-w-0 truncate font-mono text-xs">{entry.slug}</code>
                <CopyButton
                  {...kitProps.copyButton}
                  copyLabel={t("stash.copy.slug")}
                  onClick={() => copy(entry.slug)}
                />
              </span>
            }
          />
          <KeyValueRow
            label={t("stash.script.id")}
            value={<span className="font-mono text-xs text-muted-foreground">{entry.id}</span>}
          />
        </KeyValueList>
        {entry.snippet && (
          <CodeBlock
            {...kitProps.codeBlock}
            code={entry.snippet}
            language="ts"
            label={t("stash.script.snippet")}
            onCopy={copy}
            className="mt-1.5"
          />
        )}
      </Group>
      <Group title={t("stash.bound.title")}>
        <div className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-2.5">
          <BindingChips
            {...kitProps.bindingChips}
            label={t("stash.bound.title")}
            items={bindings}
            empty={t("stash.bound.empty")}
            onRemove={(id: string) =>
              save((e) => ({
                sites: e.sites.filter((x) => `site-${x}` !== id),
                apps: e.apps.filter((x) => `app-${x}` !== id),
              }))
            }
          />
          <form
            className="flex min-w-0 gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (site.trim()) save((x) => ({ sites: [...x.sites, site.trim()] }))
              setSite("")
            }}
          >
            <Input
              aria-label={t("stash.bindings.site")}
              placeholder={t("stash.bindings.add")}
              value={site}
              onChange={(e) => setSite(e.target.value)}
              maxLength={200}
            />
            <Button type="submit" size="sm" variant="ghost">
              <Plus aria-hidden />
              {t("stash.bound.bind")}
            </Button>
          </form>
        </div>
      </Group>
      <Group title={t("stash.comment.title")}>
        <Textarea
          aria-label={t("stash.comment.title")}
          placeholder={t("stash.comment.placeholder")}
          value={note}
          maxLength={2000}
          onChange={(e) => setNote(e.target.value)}
          onBlur={() => note !== entry.note && save(() => ({ note }))}
        />
      </Group>
      <EntryDialog
        open={editing}
        onOpenChange={setEditing}
        entry={entry}
        put={put}
        onSaved={onChanged}
        onStale={onFailed}
      />
      <Dialog open={deleting} onOpenChange={setDeleting}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("common.action.delete")}
          description={t("stash.delete.question")}
          footer={
            <>
              <Button onClick={() => setDeleting(false)}>{t("common.action.cancel")}</Button>
              <Button
                variant="danger"
                onClick={() => void attempt(() => stashDelete({ id: entry.id }).then(onDeleted))}
              >
                {t("common.action.delete")}
              </Button>
            </>
          }
        />
      </Dialog>
    </div>
  )
}

function HistoryPane({ entry, usage, onAll }: { entry: StashEntry; usage: boolean; onAll: () => void }) {
  const shown = usage ? entry.history.filter((h) => h.change === "read" || h.change === "reveal") : entry.history
  const items: ChangeHistoryItem[] = shown.map((h) => ({
    id: String(h.id),
    actor: actorKind(h.actor.kind),
    actorDetail: h.actor.name || undefined,
    time: dateTime(h.at),
    summary: h.summary,
    kind: changeKinds[h.change] ?? "other",
  }))
  return (
    <div className="grid min-w-0 content-start">
      <div className="sticky top-0 z-10 flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border bg-background/88 px-3 py-1.5 backdrop-blur-sm">
        <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("stash.history.title")}</h2>
        {usage ? (
          <Chip pressed onClick={onAll}>
            {t("stash.menu.showUsage")}
          </Chip>
        ) : (
          <span className="text-2xs text-muted-foreground tabular-nums">
            {t("stash.history.count", { count: entry.changes })}
          </span>
        )}
      </div>
      <div className="grid min-w-0 gap-3.5 px-4.5 py-4">
        <ChangeHistory {...kitProps.changeHistory} items={items} />
      </div>
    </div>
  )
}

function EntryDialog({
  open,
  onOpenChange,
  entry,
  put,
  onSaved,
  onStale,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  entry: StashEntry
  put: ReturnType<typeof saver>
  onSaved: () => void
  onStale: (e: unknown) => void
}) {
  const [error, setError] = useState<string>()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("stash.edit.title", { name: entry.name })}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            const value = formText(f, "value")
            const codeOnly = shownKind(entry) === "otp"
            put(() => ({
              name: formText(f, "name"),
              username: formText(f, "username"),
              ...(!value ? {} : codeOnly ? { seed: value } : { value }),
            }))
              .then(() => {
                onOpenChange(false)
                onSaved()
              })
              .catch((err: unknown) => {
                if (!isStale(err)) return setError(errorText(err))
                onOpenChange(false)
                onStale(err)
              })
          }}
        >
          <Field label={t("stash.new.name")}>
            <Input name="name" required maxLength={200} defaultValue={entry.name} />
          </Field>
          <Field label={t("stash.value.username")}>
            <Input name="username" maxLength={300} autoComplete="off" defaultValue={entry.username} />
          </Field>
          <Field label={t("stash.new.value")} description={t("stash.edit.valueKeep")} error={error}>
            <Input name="value" type="password" autoComplete="new-password" maxLength={16384} />
          </Field>
          <Button type="submit" variant="primary">
            {t("common.action.save")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ImportDialog({
  open,
  onOpenChange,
  onDone,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  onDone: () => void
}) {
  const [result, setResult] = useState<string>()
  const [busy, setBusy] = useState(false)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("stash.import.title")}
        description={t("stash.import.description")}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const file = new FormData(e.currentTarget).get("file")
            if (!(file instanceof File) || file.size > 1 << 20) return
            setBusy(true)
            file
              .text()
              .then((csv) => stashImport({ csv }))
              .then((r) => {
                setResult(t("stash.import.result", { imported: r.imported, skipped: r.skipped }))
                onDone()
              })
              .catch((err: unknown) => setResult(errorText(err)))
              .finally(() => setBusy(false))
          }}
        >
          <Field label={t("stash.import.file")} description={result}>
            <Input name="file" type="file" accept=".csv,text/csv" required />
          </Field>
          <Button type="submit" variant="primary" disabled={busy}>
            {t("stash.import.run")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

const searchIcon = <Search aria-hidden />

export default function VaultPage({ match }: RouteProps) {
  const app = match.query.get("app") ?? ""
  const [filter, setFilter] = useState<Filter>("all")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string>()
  const [creating, setCreating] = useState(false)
  const [importing, setImporting] = useState(false)
  const [usage, setUsage] = useState(false)
  const { kind, holds } = filterQuery(filter)
  const list = useQuery(`stash:${filter}:${query}:${app}`, () =>
    stashList({ kind, holds, q: query.trim(), app, limit: 200 }),
  )
  const items = list.data?.items ?? []
  const currentId = selected ?? items[0]?.id
  const entry = useQuery(`stash-entry:${currentId ?? ""}`, () =>
    currentId ? stashGet({ id: currentId }) : Promise.resolve(undefined),
  )
  const [failed, setFailed] = useState<{ id: string; text: string }>()
  const reload = () => {
    list.reload()
    entry.reload()
  }
  const counts = list.data?.counts ?? {}
  const total = list.data?.total ?? 0
  const current = entry.data
  const inspector = useMemo(
    () =>
      current ? (
        <HistoryPane key={current.id} entry={current} usage={usage} onAll={() => setUsage(false)} />
      ) : undefined,
    [current, usage],
  )
  const actions = (
    <>
      <SlotsButton />
      <DeletedButton onRestored={reload} />
      <Button onClick={() => setImporting(true)}>
        <Upload aria-hidden />
        {t("stash.import.action")}
      </Button>
      <Button variant="primary" onClick={() => setCreating(true)}>
        <Plus aria-hidden />
        {t("stash.page.new")}
      </Button>
    </>
  )
  return (
    <PageShell
      section="vault"
      actions={actions}
      status={t("stash.page.status", { entries: total, passwords: counts.password ?? 0 })}
      inspector={inspector}
      inspectorLabel={t("stash.history.title")}
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={selected ? "detail" : "list"}
        onBack={() => setSelected(undefined)}
        listWidth="18.75rem"
        listLabel={t("stash.list.label")}
        detailLabel={t("stash.detail.label")}
        list={
          <div className="flex h-full min-h-0 min-w-0 flex-col">
            <div className="grid min-w-0 gap-2 border-b border-border px-3 py-1.5">
              <Input
                variant="search"
                aria-label={t("stash.search.label")}
                placeholder={t("stash.search.placeholder")}
                value={query}
                maxLength={100}
                onChange={(e) => setQuery(e.target.value)}
                start={searchIcon}
              />
              <div role="group" aria-label={t("stash.filter.label")} className="flex min-w-0 flex-wrap gap-1.5 pt-1">
                {FILTERS.map(([key, label]) => (
                  <Chip
                    key={key}
                    pressed={filter === key}
                    count={key === "all" ? total : (counts[filterQuery(key).count] ?? 0)}
                    onClick={() => setFilter(key)}
                  >
                    {t(label)}
                  </Chip>
                ))}
                {app ? (
                  <Chip pressed onClick={() => navigate("/stash", true)}>
                    <bdi className="min-w-0 truncate">{t("stash.filter.app", { app })}</bdi>
                  </Chip>
                ) : null}
              </div>
            </div>
            <div
              role="list"
              aria-label={t("stash.list.label")}
              className="grid min-h-0 min-w-0 flex-1 content-start gap-px overflow-y-auto p-1.5"
            >
              {list.error && !list.data ? (
                <LoadError {...kitProps.loadError} onRetry={list.reload} />
              ) : items.length ? (
                items.map((e) => (
                  <div role="listitem" key={e.id} className="min-w-0">
                    <VaultRow
                      kind={shownKind(e)}
                      name={e.name}
                      detail={e.slug}
                      selected={e.id === currentId}
                      by={actorKind(e.by.kind)}
                      byLabel={e.by.name || undefined}
                      onClick={() => {
                        setSelected(e.id)
                        setUsage(false)
                      }}
                    />
                  </div>
                ))
              ) : list.loading ? null : (
                <Empty icon={<Search />} title={t("stash.empty.title")} description={t("stash.empty.description")} />
              )}
            </div>
          </div>
        }
        detail={
          <>
            <div className="mx-4.5 mt-3.5 flex min-w-0 gap-3 rounded-lg border border-border bg-surface p-3 text-sm">
              <ShieldCheck aria-hidden className="size-4 shrink-0 text-ok" />
              <div className="grid min-w-0 gap-1">
                <p className="font-semibold">{t("stash.risk.encrypted.title")}</p>
                <p className="text-muted-foreground">{t("stash.risk.encrypted.body")}</p>
              </div>
            </div>
            {current && failed?.id === current.id ? (
              <p role="alert" className="mx-4.5 mt-3.5 text-sm text-danger">
                {failed.text}
              </p>
            ) : null}
            {current ? (
              <Detail
                key={`${current.id}:${current.version}`}
                entry={current}
                onChanged={() => {
                  setFailed(undefined)
                  reload()
                }}
                onFailed={(e) => {
                  const text = isStale(e) ? t("stash.edit.stale") : e instanceof Error ? e.message : t("app.error")
                  setFailed({ id: current.id, text })
                  reload()
                }}
                onDeleted={() => {
                  setSelected(undefined)
                  reload()
                }}
                onDuplicated={(id) => {
                  setSelected(id)
                  reload()
                }}
                onShowUsage={() => setUsage(true)}
              />
            ) : null}
          </>
        }
      />
      <NewEntry
        open={creating}
        onOpenChange={setCreating}
        onSaved={(id) => {
          setSelected(id)
          reload()
        }}
      />
      <ImportDialog open={importing} onOpenChange={setImporting} onDone={reload} />
    </PageShell>
  )
}
