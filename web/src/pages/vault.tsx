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
  Empty,
  Field,
  InlineConfirm,
  Input,
  KeyValueList,
  KeyValueRow,
  LoadError,
  OtpCode,
  SecretValue,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Switch,
  Tag,
  Textarea,
  VaultKindIcon,
  VaultRow,
  WalletFace,
  type ActorKind,
  type BindingItem,
  type ChangeHistoryItem,
  type ChangeKind,
  type VaultKind,
} from "@popcan/ui"
import { Fingerprint, Plus, Search, ShieldCheck, Upload } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  stashCreate,
  stashDelete,
  stashGet,
  stashImport,
  stashList,
  stashOtp,
  stashReveal,
  stashUpdate,
  type StashEntry,
  type StashInput,
  type StashOTP,
  type StashSecret,
} from "../api/api.gen"
import { t } from "../i18n"
import { formText } from "../lib/form"
import { dateTime } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { navigate } from "../lib/router"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { kitProps } from "../i18n/kit.gen"

type StoredKind = Exclude<VaultKind, "note">
type Filter = "all" | StoredKind

const KINDS: readonly StoredKind[] = ["password", "otp", "passkey", "key", "variable", "persona", "card"]

const FILTERS: readonly [Filter, string][] = [
  ["all", "common.filter.all"],
  ["password", "stash.filter.passwords"],
  ["otp", "stash.filter.otp"],
  ["passkey", "stash.filter.passkeys"],
  ["key", "stash.filter.keys"],
  ["variable", "stash.filter.variables"],
  ["persona", "stash.filter.personas"],
  ["card", "stash.filter.cards"],
]

const changeKinds: Record<string, ChangeKind> = {
  create: "create",
  value: "value",
  read: "read",
  reveal: "read",
  edit: "other",
}

function actorKind(k: string): ActorKind {
  return (["you", "agent", "mcp", "skill", "task"] as const).find((a) => a === k) ?? "agent"
}

function copy(text: string) {
  void navigator.clipboard.writeText(text)
}

function Group({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="grid min-w-0 gap-1.5">
      <div className="flex min-w-0 items-center gap-2">
        <h3 className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">{title}</h3>
        {action}
      </div>
      {children}
    </section>
  )
}

function useSecret(id: string) {
  const [secret, setSecret] = useState<StashSecret>()
  const [otp, setOtp] = useState<StashOTP>()
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const guard = (fn: () => Promise<void>) => {
    fn().catch((e: unknown) => {
      if (needsReauth(e)) setReauth(() => () => void fn())
    })
  }
  const reveal = () => guard(async () => setSecret(await stashReveal({ id })))
  const code = () => guard(async () => setOtp(await stashOtp({ id })))
  const dialog = (
    <Reauth
      open={reauth !== null}
      onOpenChange={(o) => !o && setReauth(null)}
      onDone={() => {
        reauth?.()
        setReauth(null)
      }}
    />
  )
  return { secret, otp, reveal, code, hide: () => setSecret(undefined), dialog }
}

function ValueGroup({ entry, s }: { entry: StashEntry; s: ReturnType<typeof useSecret> }) {
  const now = useNow(1000)
  const label =
    entry.kind === "otp"
      ? t("stash.value.code")
      : entry.kind === "password"
        ? t("stash.value.password")
        : t("stash.value.value")
  let value: ReactNode
  if (entry.kind === "otp") {
    value =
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
  } else if (entry.kind === "passkey") {
    value = (
      <Tag>
        <Fingerprint aria-hidden />
        {t("stash.value.passkey")}
      </Tag>
    )
  } else {
    value = (
      <SecretValue
        {...kitProps.secretValue}
        label={label}
        value={s.secret?.value ?? "••••••••"}
        revealed={s.secret !== undefined}
        onRevealedChange={(r) => (r ? s.reveal() : s.hide())}
        onCopy={s.secret ? copy : undefined}
        maskLength={14}
        copyLabel={t("stash.copy.value")}
        align="end"
      />
    )
  }
  return (
    <Group title={t("stash.value.title")}>
      <KeyValueList>
        {entry.username ? <KeyValueRow label={t("stash.value.username")} value={entry.username} mono /> : null}
        <KeyValueRow label={label} value={value} />
        {entry.ref ? <KeyValueRow label={t("stash.ref.label")} value={entry.ref} mono /> : null}
        {s.secret && !s.secret.resolved ? (
          <KeyValueRow label="" value={<span className="text-danger">{t("stash.ref.unresolved")}</span>} />
        ) : null}
      </KeyValueList>
    </Group>
  )
}

function PersonaGroup({ entry, s }: { entry: StashEntry; s: ReturnType<typeof useSecret> }) {
  const fields = s.secret?.fields ?? entry.meta.fields ?? []
  return (
    <Group title={t("stash.persona.group.recipient")}>
      {fields.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("stash.fields.empty")}</p>
      ) : (
        <KeyValueList>
          {fields.map((f) => (
            <KeyValueRow
              key={f.label}
              label={f.label}
              value={
                f.secret ? (
                  <SecretValue
                    {...kitProps.secretValue}
                    label={f.label}
                    value={s.secret ? f.value : "••••"}
                    revealed={s.secret !== undefined}
                    onRevealedChange={(r) => (r ? s.reveal() : s.hide())}
                    maskLength={4}
                    align="end"
                  />
                ) : (
                  <span className="flex min-w-0 items-center justify-end gap-1.5">
                    <span dir="auto" className="min-w-0 truncate">
                      {f.value}
                    </span>
                    <CopyButton
                      {...kitProps.copyButton}
                      copyLabel={t("stash.copy.field", { label: f.label })}
                      onClick={() => copy(f.value)}
                    />
                  </span>
                )
              }
            />
          ))}
        </KeyValueList>
      )}
    </Group>
  )
}

function CardGroup({
  entry,
  s,
  onSave,
}: {
  entry: StashEntry
  s: ReturnType<typeof useSecret>
  onSave: (p: Partial<StashInput>) => void
}) {
  const card = entry.meta.card
  if (!card) return null
  const grouped = (s.secret?.value ?? "").replace(/(.{4})/g, "$1 ").trim()
  const meta = entry.meta
  return (
    <>
      <Group title={t("stash.card.title")}>
        <WalletFace
          {...kitProps.walletFace}
          name={entry.name}
          subtitle={card.brand}
          tone="primary"
          number={grouped || `•••• ${card.last}`}
          revealNumber={s.secret !== undefined}
          className="max-w-80"
          aria-label={t("stash.card.ariaLabel", { brand: card.brand, last: card.last })}
        >
          <span className="flex min-w-0 justify-between gap-3 font-mono">
            <span className="min-w-0 truncate">{card.holder}</span>
            <span className="tabular-nums">{card.expires}</span>
          </span>
        </WalletFace>
        <KeyValueList className="mt-1.5">
          <KeyValueRow
            label={t("stash.card.number")}
            value={
              <SecretValue
                {...kitProps.secretValue}
                label={t("stash.card.number")}
                value={grouped || card.last}
                revealed={s.secret !== undefined}
                onRevealedChange={(r) => (r ? s.reveal() : s.hide())}
                onCopy={s.secret ? copy : undefined}
                copyLabel={t("stash.copy.number")}
                align="end"
              />
            }
          />
          <KeyValueRow label={t("stash.card.expires")} value={card.expires} mono />
          <KeyValueRow label={t("stash.card.cvc")} value={s.secret?.cvc || "•••"} mono />
        </KeyValueList>
      </Group>
      <Group title={t("stash.card.pay.title")}>
        <KeyValueList>
          <KeyValueRow
            label={t("stash.card.pay.askFirst")}
            value={
              <Switch
                aria-label={t("stash.card.pay.askFirst")}
                checked={card.askFirst}
                onCheckedChange={(v) => onSave({ meta: { ...meta, card: { ...card, askFirst: v } } })}
              />
            }
          />
          <KeyValueRow label={t("stash.card.pay.limit")} value={card.limit || "—"} />
          <KeyValueRow
            label={t("stash.card.pay.boundOnly")}
            value={
              <Switch
                aria-label={t("stash.card.pay.boundOnly")}
                checked={card.boundOnly}
                onCheckedChange={(v) => onSave({ meta: { ...meta, card: { ...card, boundOnly: v } } })}
              />
            }
          />
        </KeyValueList>
      </Group>
    </>
  )
}

function inputOf(e: StashEntry): StashInput {
  return {
    kind: e.kind,
    name: e.name,
    slug: e.slug,
    username: e.username,
    note: e.note,
    meta: e.meta,
    sites: e.sites,
    apps: e.apps,
    devices: e.devices,
  }
}

function Detail({ entry, onChanged, onDeleted }: { entry: StashEntry; onChanged: () => void; onDeleted: () => void }) {
  const s = useSecret(entry.id)
  const [editing, setEditing] = useState(false)
  const [note, setNote] = useState(entry.note)
  const [site, setSite] = useState("")
  const save = (p: Partial<StashInput>) =>
    void stashUpdate({ id: entry.id }, { ...inputOf(entry), ...p }).then(onChanged)
  const bindings: BindingItem[] = [
    ...entry.sites.map((x): BindingItem => ({ id: `site-${x}`, kind: "site", label: x, removable: true })),
    ...entry.apps.map((x): BindingItem => ({ id: `app-${x}`, kind: "app", label: x, removable: true })),
    ...entry.devices.map((x): BindingItem => ({ id: `device-${x}`, kind: "device", label: x, removable: true })),
  ]
  return (
    <div className="grid min-w-0 gap-3.5 px-4.5 py-4">
      {s.dialog}
      <div className="flex min-w-0 items-center gap-3">
        <VaultKindIcon kind={entry.kind} size="lg" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2 className="text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]" dir="auto">
            {entry.name}
          </h2>
          <div className="flex min-w-0 flex-wrap items-center gap-1 text-sm text-muted-foreground">
            <span>{t(`stash.kind.${entry.kind}`)}</span>
            <span aria-hidden>·</span>
            <span className="tabular-nums">{t("stash.detail.edited", { time: dateTime(entry.updatedAt) })}</span>
            <ActorTag actor={actorKind(entry.by.kind)} detail={entry.by.name || undefined} />
          </div>
        </div>
        <Button size="sm" onClick={() => setEditing(true)}>
          {t("common.action.edit")}
        </Button>
        <InlineConfirm
          {...kitProps.inlineConfirm}
          label={t("common.action.delete")}
          question={t("stash.delete.question")}
          confirmLabel={t("common.action.delete")}
          tone="danger"
          onConfirm={() => void stashDelete({ id: entry.id }).then(onDeleted)}
        />
      </div>
      {entry.kind === "persona" ? (
        <PersonaGroup entry={entry} s={s} />
      ) : entry.kind === "card" ? (
        <CardGroup entry={entry} s={s} onSave={save} />
      ) : (
        <ValueGroup entry={entry} s={s} />
      )}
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
        <CodeBlock
          {...kitProps.codeBlock}
          code={entry.snippet}
          language="ts"
          label={t("stash.script.snippet")}
          onCopy={copy}
          className="mt-1.5"
        />
      </Group>
      <Group title={t("stash.bound.title")}>
        <div className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-2.5">
          <BindingChips
            {...kitProps.bindingChips}
            label={t("stash.bound.title")}
            items={bindings}
            empty={t("stash.bound.empty")}
            onRemove={(id: string) =>
              save({
                sites: entry.sites.filter((x) => `site-${x}` !== id),
                apps: entry.apps.filter((x) => `app-${x}` !== id),
                devices: entry.devices.filter((x) => `device-${x}` !== id),
              })
            }
          />
          <form
            className="flex min-w-0 gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (site.trim()) save({ sites: [...entry.sites, site.trim()] })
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
          onBlur={() => note !== entry.note && save({ note })}
        />
      </Group>
      <EntryDialog open={editing} onOpenChange={setEditing} entry={entry} onSaved={onChanged} />
    </div>
  )
}

function HistoryPane({ entry }: { entry: StashEntry }) {
  const items: ChangeHistoryItem[] = entry.history.map((h) => ({
    id: String(h.id),
    actor: actorKind(h.actor.kind),
    actorDetail: h.actor.name || undefined,
    time: dateTime(h.at),
    summary: h.summary,
    kind: changeKinds[h.change] ?? "other",
  }))
  const r = entry.meta.readers
  return (
    <div className="grid min-w-0 content-start">
      <div className="sticky top-0 z-10 flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border bg-background/88 px-3 py-1.5 backdrop-blur-sm">
        <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("stash.history.title")}</h2>
        <span className="text-2xs text-muted-foreground tabular-nums">
          {t("stash.history.count", { count: entry.changes })}
        </span>
      </div>
      <div className="grid min-w-0 gap-3.5 px-4.5 py-4">
        <ChangeHistory {...kitProps.changeHistory} items={items} />
        <Group title={t("stash.readers.title")}>
          <KeyValueList>
            <KeyValueRow label={t("stash.readers.skills")} value={t(`stash.readers.${r.skills}`)} />
            <KeyValueRow label={t("stash.readers.agents")} value={t(`stash.readers.${r.agents}`)} />
            <KeyValueRow label={t("stash.readers.mcp")} value={t(`stash.readers.${r.mcp}`)} />
          </KeyValueList>
        </Group>
      </div>
    </div>
  )
}

function EntryDialog({
  open,
  onOpenChange,
  entry,
  onSaved,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  entry?: StashEntry
  onSaved: (id: string) => void
}) {
  const [kind, setKind] = useState<StoredKind>(entry?.kind ?? "password")
  const [error, setError] = useState<string>()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={entry ? t("stash.edit.title", { name: entry.name }) : t("stash.new.title")}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            const value = formText(f, "value")
            const body: StashInput = {
              ...(entry ? inputOf(entry) : { kind }),
              name: formText(f, "name"),
              username: formText(f, "username"),
              ...(value || !entry ? { value } : {}),
            }
            const p = entry ? stashUpdate({ id: entry.id }, body) : stashCreate(body)
            p.then((r) => {
              onOpenChange(false)
              onSaved(r.id)
            }).catch((err: unknown) => setError(err instanceof Error ? err.message : t("app.error")))
          }}
        >
          {entry ? null : (
            <Field label={t("stash.new.kind")}>
              <Select value={kind} onValueChange={(v) => setKind(v as StoredKind)}>
                <SelectTrigger />
                <SelectContent>
                  {KINDS.map((k) => (
                    <SelectItem key={k} value={k}>
                      {t(`stash.kind.${k}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          )}
          <Field label={t("stash.new.name")}>
            <Input name="name" required maxLength={200} defaultValue={entry?.name} />
          </Field>
          <Field label={t("stash.value.username")}>
            <Input name="username" maxLength={300} autoComplete="off" defaultValue={entry?.username} />
          </Field>
          <Field
            label={t("stash.new.value")}
            description={entry ? t("stash.edit.valueKeep") : t("stash.new.valueHint")}
            error={error}
          >
            <Input name="value" type="password" autoComplete="new-password" maxLength={16384} />
          </Field>
          <Button type="submit" variant="primary">
            {entry ? t("common.action.save") : t("stash.new.create")}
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
              .catch((err: unknown) => setResult(err instanceof Error ? err.message : t("app.error")))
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
  const kind = filter === "all" ? "" : filter
  const list = useQuery(`stash:${kind}:${query}:${app}`, () =>
    stashList({ kind, q: query.trim(), app, limit: 200 }),
  )
  const items = list.data?.items ?? []
  const currentId = selected ?? items[0]?.id
  const entry = useQuery(`stash-entry:${currentId ?? ""}`, () =>
    currentId ? stashGet({ id: currentId }) : Promise.resolve(undefined),
  )
  const reload = () => {
    list.reload()
    entry.reload()
  }
  const counts = list.data?.counts ?? {}
  const total = list.data?.total ?? 0
  const current = entry.data
  const inspector = useMemo(() => (current ? <HistoryPane key={current.id} entry={current} /> : undefined), [current])
  const actions = (
    <>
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
      subtitle={t("stash.page.subtitleEncrypted")}
      actions={actions}
      status={t("stash.page.status", { entries: total, passwords: counts.password ?? 0 })}
      inspector={inspector}
      inspectorLabel={t("stash.history.title")}
    >
      <div className="flex h-full min-h-0 min-w-0">
        <div className="flex w-75 min-w-0 shrink-0 flex-col border-e border-border bg-background">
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
                  count={key === "all" ? total : (counts[key] ?? 0)}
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
                    kind={e.kind}
                    name={e.name}
                    detail={e.slug}
                    selected={e.id === currentId}
                    by={actorKind(e.by.kind)}
                    byLabel={e.by.name || undefined}
                    onClick={() => setSelected(e.id)}
                  />
                </div>
              ))
            ) : list.loading ? null : (
              <Empty icon={<Search />} title={t("stash.empty.title")} description={t("stash.empty.description")} />
            )}
          </div>
        </div>
        <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">
          <div className="mx-4.5 mt-3.5 flex min-w-0 gap-3 rounded-lg border border-border bg-surface p-3 text-sm">
            <ShieldCheck aria-hidden className="size-4 shrink-0 text-ok" />
            <div className="grid min-w-0 gap-1">
              <p className="font-semibold">{t("stash.risk.encrypted.title")}</p>
              <p className="text-muted-foreground">{t("stash.risk.encrypted.body")}</p>
            </div>
          </div>
          {current ? (
            <Detail
              key={`${current.id}:${current.updatedAt}`}
              entry={current}
              onChanged={reload}
              onDeleted={() => {
                setSelected(undefined)
                reload()
              }}
            />
          ) : null}
        </div>
      </div>
      <EntryDialog
        key={creating ? "open" : "closed"}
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
