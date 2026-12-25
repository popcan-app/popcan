import {
  AccountCard,
  Button,
  Callout,
  Checkbox,
  CopyField,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  Field,
  Input,
  LoadError,
  MailAccountSettings,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Skeleton,
  Switch,
  Tag,
  Textarea,
  type MailAccountSettingsValue,
} from "@popcan/ui"
import { Plus } from "lucide-react"
import { useState } from "react"
import {
  mailAccountsCreate,
  mailAccountsDelete,
  mailAccountsFolders,
  mailAccountsFoldersUpdate,
  mailAccountsIdentity,
  mailAccountsSync,
  mailAccountsUpdate,
  type MailAccount,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy, errorText } from "../lib/act"
import { when } from "../lib/format"
import type { Settings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import {
  emptyForm,
  formOf,
  formProblem,
  inputOf,
  parseIdList,
  providers,
  sameList,
  toggleId,
  type AccountForm,
} from "./mail-model"
import { accountError, kindLabel, mailIcon, warnIcon } from "./mail-shared"
import { LimitsLink } from "./send-limits"

function SecuritySelect({
  value,
  onChange,
  label,
}: {
  value: AccountForm["imapSecurity"]
  onChange: (v: AccountForm["imapSecurity"]) => void
  label: string
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as AccountForm["imapSecurity"])}>
      <SelectTrigger aria-label={label} />
      <SelectContent>
        <SelectItem value="tls">{t("mailp.account.security.tls")}</SelectItem>
        <SelectItem value="starttls">{t("mailp.account.security.starttls")}</SelectItem>
        <SelectItem value="none">{t("mailp.account.security.none")}</SelectItem>
      </SelectContent>
    </Select>
  )
}

function AccountEditor({
  account,
  onClose,
  onSaved,
}: {
  account: MailAccount | null
  onClose: () => void
  onSaved: () => void
}) {
  const [f, setF] = useState<AccountForm>(() => (account ? formOf(account) : emptyForm()))
  const [enabled, setEnabled] = useState(account?.enabled ?? true)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const set = <K extends keyof AccountForm>(k: K, v: AccountForm[K]) => setF((x) => ({ ...x, [k]: v }))
  const text = (k: keyof AccountForm) => ({
    value: f[k],
    onChange: (e: { target: { value: string } }) => set(k, e.target.value as never),
  })
  const editing = account !== null
  const problem = formProblem(f, editing)
  const submit = () => {
    if (problem) {
      setError(t(`mailp.account.problem.${problem}`))
      return
    }
    setBusy(true)
    setError(undefined)
    const body = inputOf(f, enabled)
    ;(account ? mailAccountsUpdate({ id: account.id }, body) : mailAccountsCreate(body))
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={account ? t("mailp.account.edit.title", { name: account.name }) : t("mailp.account.add.title")}
        className="max-w-2xl"
      >
        <form
          className="grid max-h-[70vh] gap-3 overflow-y-auto pe-1"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <div className="grid grid-cols-2 gap-3">
            <Field label={t("mailp.account.field.name")}>
              <Input maxLength={100} {...text("name")} />
            </Field>
            <Field label={t("mailp.account.field.address")}>
              <Input type="email" maxLength={254} {...text("address")} />
            </Field>
          </div>
          <Field label={t("mailp.account.field.kind")}>
            <SegmentedControl
              aria-label={t("mailp.account.field.kind")}
              value={f.kind}
              onValueChange={(v) => !editing && set("kind", v as AccountForm["kind"])}
            >
              <SegmentedControlItem value="imap" disabled={editing}>
                {t("mailp.account.kind.imap")}
              </SegmentedControlItem>
              <SegmentedControlItem value="webhook" disabled={editing}>
                {t("mailp.account.kind.webhook")}
              </SegmentedControlItem>
            </SegmentedControl>
          </Field>
          <h3 className="text-label font-semibold text-muted-foreground">{t("mailp.account.receive.title")}</h3>
          {f.kind === "imap" ? (
            <>
              <div className="grid min-w-0 grid-cols-2 gap-3 *:first:max-sm:col-span-2 sm:grid-cols-[minmax(0,1fr)_6rem_9rem]">
                <Field label={t("mailp.account.field.host")}>
                  <Input maxLength={253} placeholder="imap.example.com" {...text("imapHost")} />
                </Field>
                <Field label={t("mailp.account.field.port")}>
                  <Input inputMode="numeric" maxLength={5} className="tabular-nums" {...text("imapPort")} />
                </Field>
                <Field label={t("mailp.account.field.security")}>
                  <SecuritySelect
                    label={t("mailp.account.field.security")}
                    value={f.imapSecurity}
                    onChange={(v) => set("imapSecurity", v)}
                  />
                </Field>
              </div>
              <Field label={t("mailp.account.field.username.label")}>
                <Input
                  maxLength={254}
                  placeholder={t("mailp.account.field.username.placeholder")}
                  {...text("imapUser")}
                />
              </Field>
              <Field
                label={t("mailp.account.field.password.label")}
                description={editing && account.hasPassword ? t("mailp.account.field.password.keep") : undefined}
              >
                <Input type="password" maxLength={1000} autoComplete="new-password" {...text("password")} />
              </Field>
            </>
          ) : (
            <>
              <Field label={t("mailp.account.field.provider")}>
                <Select
                  value={f.hookProvider}
                  onValueChange={(v) => set("hookProvider", v as AccountForm["hookProvider"])}
                >
                  <SelectTrigger aria-label={t("mailp.account.field.provider")} />
                  <SelectContent>
                    {providers.map((p) => (
                      <SelectItem key={p} value={p}>
                        {t(`mailp.account.provider.${p}`)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              {f.hookProvider === "mailgun" && (
                <Field
                  label={t("mailp.account.field.signingKey")}
                  description={editing && account.hook?.hasKey ? t("mailp.account.field.password.keep") : undefined}
                >
                  <Input type="password" maxLength={1000} autoComplete="new-password" {...text("signingKey")} />
                </Field>
              )}
            </>
          )}
          <h3 className="text-label font-semibold text-muted-foreground">{t("mailp.account.send.title")}</h3>
          <p className="text-xs text-muted-foreground">{t("mailp.account.send.description")}</p>
          <div className="grid min-w-0 grid-cols-2 gap-3 *:first:max-sm:col-span-2 sm:grid-cols-[minmax(0,1fr)_6rem_9rem]">
            <Field label={t("mailp.account.field.host")}>
              <Input maxLength={253} placeholder="smtp.example.com" {...text("smtpHost")} />
            </Field>
            <Field label={t("mailp.account.field.port")}>
              <Input inputMode="numeric" maxLength={5} className="tabular-nums" {...text("smtpPort")} />
            </Field>
            <Field label={t("mailp.account.field.security")}>
              <SecuritySelect
                label={t("mailp.account.field.security")}
                value={f.smtpSecurity}
                onChange={(v) => set("smtpSecurity", v)}
              />
            </Field>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t("mailp.account.field.username.label")}>
              <Input
                maxLength={254}
                placeholder={t("mailp.account.field.username.placeholder")}
                {...text("smtpUser")}
              />
            </Field>
            <Field
              label={t("mailp.account.field.smtpPassword.label")}
              description={f.kind === "imap" ? t("mailp.account.field.smtpPassword.same") : undefined}
            >
              <Input type="password" maxLength={1000} autoComplete="new-password" {...text("smtpPassword")} />
            </Field>
          </div>
          {!editing && (
            <div className="grid grid-cols-2 gap-3">
              <Field label={t("mailp.account.field.displayName")}>
                <Input maxLength={200} {...text("displayName")} />
              </Field>
              <Field label={t("mailp.account.field.signature")}>
                <Textarea rows={2} maxLength={2000} {...text("signature")} />
              </Field>
            </div>
          )}
          <Field label={t("mailp.account.enabled")} error={error}>
            <Switch aria-label={t("mailp.account.enabled")} checked={enabled} onCheckedChange={setEnabled} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={busy}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function FoldersDialog({
  account,
  onClose,
  onSaved,
}: {
  account: MailAccount
  onClose: () => void
  onSaved: () => void
}) {
  const q = useQuery(`mail:folders:${account.id}`, () => mailAccountsFolders({ id: account.id }))
  const [picked, setPicked] = useState<string[] | undefined>()
  const [error, setError] = useState<string>()
  const items = q.data?.items ?? []
  const chosen = picked ?? items.filter((f) => f.selected).map((f) => f.name)
  const set = (name: string, on: boolean) => setPicked(parseIdList(toggleId(chosen, name, on)))
  const save = () => {
    if (chosen.length === 0) {
      setError(t("mailp.account.folders.none"))
      return
    }
    setError(undefined)
    mailAccountsFoldersUpdate({ id: account.id }, { folders: chosen })
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("mailp.account.folders.title", { name: account.name })}
        className="max-w-lg"
      >
        <div className="grid gap-3">
          <p className="text-sm text-muted-foreground">{t("mailp.account.folders.description")}</p>
          {q.error && !q.data ? (
            <LoadError {...kitProps.loadError} onRetry={q.reload} />
          ) : !q.data ? (
            <Skeleton className="h-24" />
          ) : (
            <ul className="grid max-h-[50vh] gap-0.5 overflow-y-auto">
              {items.map((f) => (
                <li key={f.name} className="flex min-h-8 min-w-0 items-center gap-2">
                  <label className="flex min-w-0 flex-1 items-center gap-2 text-sm">
                    <Checkbox
                      checked={chosen.includes(f.name)}
                      disabled={!chosen.includes(f.name) && chosen.length >= 20}
                      onCheckedChange={(v) => set(f.name, v === true)}
                    />
                    <bdi className="min-w-0 truncate font-mono text-xs">{f.name}</bdi>
                  </label>
                  <Tag size="sm">{t(`mailp.folders.${f.target}`)}</Tag>
                </li>
              ))}
            </ul>
          )}
          {error && <Callout tone="danger" icon={warnIcon} title={error} />}
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="button" variant="primary" disabled={!q.data} onClick={save}>
              {t("common.action.save")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function Identity({ account, onSaved }: { account: MailAccount; onSaved: () => void }) {
  const initial: MailAccountSettingsValue = {
    displayName: account.displayName,
    signature: account.signature,
    aliases: account.sendAs,
  }
  const [value, setValue] = useState(initial)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const dirty =
    value.displayName !== initial.displayName ||
    value.signature !== initial.signature ||
    !sameList(value.aliases, initial.aliases)
  const save = () => {
    setBusy(true)
    setError(undefined)
    mailAccountsIdentity(
      { id: account.id },
      { displayName: value.displayName.trim(), signature: value.signature, sendAs: [...value.aliases] },
    )
      .then(onSaved)
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <MailAccountSettings
      {...kitProps.mailAccountSettings}
      title={account.name}
      address={account.address}
      value={value}
      onChange={setValue}
      signatureMaxLength={2000}
      aliasLimit={10}
      disabled={busy}
    >
      {(dirty || error) && (
        <div className="flex min-w-0 flex-wrap items-center justify-end gap-2 px-3 py-2">
          {error && <span className="min-w-0 flex-1 text-xs text-danger">{error}</span>}
          <Button size="sm" onClick={() => setValue(initial)} disabled={busy}>
            {t("common.action.cancel")}
          </Button>
          <Button size="sm" variant="primary" onClick={save} disabled={busy || !dirty}>
            {t("common.action.save")}
          </Button>
        </div>
      )}
    </MailAccountSettings>
  )
}

function MailboxesDialog({
  accounts,
  value,
  onClose,
  onSave,
}: {
  accounts: readonly MailAccount[]
  value: string
  onClose: () => void
  onSave: (v: string) => void
}) {
  const [ids, setIds] = useState(() => parseIdList(value).filter((id) => accounts.some((a) => a.id === id)))
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("inbox.mail.agents.mailboxes")}>
        <div className="grid gap-3">
          <p className="text-sm text-muted-foreground">{t("mailp.agents.mailboxes.description")}</p>
          <ul className="grid gap-0.5">
            {accounts.map((a) => (
              <li key={a.id}>
                <label className="flex min-h-8 min-w-0 items-center gap-2 text-sm">
                  <Checkbox
                    checked={ids.includes(a.id)}
                    onCheckedChange={(v) => setIds(parseIdList(toggleId(ids, a.id, v === true)))}
                  />
                  <span className="min-w-0 truncate">{a.name}</span>
                  <bdi className="min-w-0 truncate font-mono text-xs text-muted-foreground">{a.address}</bdi>
                </label>
              </li>
            ))}
          </ul>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button
              type="button"
              variant="primary"
              onClick={() => {
                onSave(ids.join(","))
                onClose()
              }}
            >
              {t("common.action.save")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function seenBy(accounts: readonly MailAccount[], value: string): string {
  const ids = parseIdList(value)
  const names = accounts.filter((a) => ids.includes(a.id)).map((a) => a.name)
  return names.length ? names.join(", ") : t("mailp.agents.mailboxes.all")
}

function PolicyGroups({
  accounts,
  settings,
  onError,
}: {
  accounts: readonly MailAccount[]
  settings: Settings
  onError: (e: string) => void
}) {
  const [choosing, setChoosing] = useState(false)
  const set = (key: string, value: string) => {
    settings.put(key, value).catch((e: unknown) => onError(errorText(e)))
  }
  if (!settings.ready) return <Skeleton className="h-40" />
  const read = [
    { value: "nothing", label: t("inbox.mail.agents.read.nothing") },
    { value: "codes", label: t("inbox.mail.agents.read.codesReceipts") },
    { value: "all", label: t("inbox.mail.agents.read.everything") },
  ]
  const send = [
    { value: "never", label: t("inbox.mail.agents.send.never") },
    { value: "auto", label: t("inbox.mail.agents.send.auto") },
    { value: "ask", label: t("inbox.mail.agents.send.ask") },
    { value: "replies", label: t("inbox.mail.agents.send.repliesOnly") },
  ]
  const check = [
    { value: "push", label: t("inbox.mail.sync.check.push") },
    { value: "5", label: t("inbox.mail.sync.check.every", { minutes: 5 }) },
    { value: "15", label: t("inbox.mail.sync.check.every", { minutes: 15 }) },
  ]
  const keep = [
    { value: "30", label: t("inbox.mail.sync.keep.days", { days: 30 }) },
    { value: "90", label: t("inbox.mail.sync.keep.days", { days: 90 }) },
    { value: "all", label: t("inbox.mail.sync.keep.everything") },
  ]
  const images = [
    { value: "never", label: t("inbox.mail.sync.images.never") },
    { value: "contacts", label: t("inbox.mail.sync.images.contacts") },
    { value: "always", label: t("inbox.mail.sync.images.always") },
  ]
  return (
    <>
      <SettingsGroup title={t("inbox.mail.sync.title")}>
        <SettingsRow label={t("inbox.mail.sync.check.label")}>
          <SettingsSelect
            label={t("inbox.mail.sync.check.label")}
            value={settings.get("mail.checkEvery")}
            options={check}
            onValueChange={(v) => set("mail.checkEvery", v)}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.mail.sync.keep.label")} description={t("inbox.mail.sync.keep.description")}>
          <SettingsSelect
            label={t("inbox.mail.sync.keep.aria")}
            value={settings.get("mail.keep")}
            options={keep}
            onValueChange={(v) => set("mail.keep", v)}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.mail.sync.images.label")} description={t("mailp.sync.images.description")}>
          <SettingsSelect
            label={t("inbox.mail.sync.images.label")}
            value={settings.get("mail.remoteImages")}
            options={images}
            onValueChange={(v) => set("mail.remoteImages", v)}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("inbox.mail.agents.title")}>
        <SettingsRow label={t("inbox.mail.agents.read.label")} description={t("mailp.agents.read.description")}>
          <SettingsSelect
            label={t("inbox.mail.agents.read.aria")}
            value={settings.get("mail.agentRead")}
            options={read}
            onValueChange={(v) => set("mail.agentRead", v)}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.mail.agents.send.label")} description={t("inbox.mail.agents.send.description")}>
          <SettingsSelect
            label={t("inbox.mail.agents.send.aria")}
            value={settings.get("mail.agentSend")}
            options={send}
            onValueChange={(v) => set("mail.agentSend", v)}
          />
        </SettingsRow>
        <LimitsLink />
        <SettingsRow label={t("inbox.mail.agents.codes.label")} description={t("inbox.mail.agents.codes.description")}>
          <Switch
            aria-label={t("inbox.mail.agents.codes.aria")}
            checked={settings.get("mail.agentCodes") === "true"}
            onCheckedChange={(v) => set("mail.agentCodes", String(v))}
          />
        </SettingsRow>
        <SettingsRow
          label={t("inbox.mail.agents.mailboxes")}
          description={seenBy(accounts, settings.get("mail.agentMailboxes"))}
        >
          <Button size="sm" onClick={() => setChoosing(true)}>
            {t("common.action.edit")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      {choosing && (
        <MailboxesDialog
          accounts={accounts}
          value={settings.get("mail.agentMailboxes")}
          onClose={() => setChoosing(false)}
          onSave={(v) => set("mail.agentMailboxes", v)}
        />
      )}
    </>
  )
}

export function AccountsTab({
  accounts,
  settings,
  onChanged,
}: {
  accounts: readonly MailAccount[]
  settings: Settings
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [editing, setEditing] = useState<MailAccount | null | undefined>()
  const [folders, setFolders] = useState<MailAccount>()
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChanged).catch((e: unknown) => setError(errorText(e)))
  }
  const senders = accounts.filter((a) => a.canSend)
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <section className="grid min-w-0 gap-1.5">
        <div className="flex min-h-6 min-w-0 flex-wrap items-center gap-2 ps-1">
          <h2 className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">
            {t("inbox.mail.accounts.mailboxes")}
          </h2>
          <Button size="sm" variant="primary" onClick={() => setEditing(null)}>
            <Plus aria-hidden />
            {t("inbox.mail.accounts.add")}
          </Button>
        </div>
        {error && <Callout tone="danger" icon={warnIcon} title={error} />}
        {accounts.length === 0 ? (
          <Empty
            icon={mailIcon}
            title={t("mailp.accounts.empty.title")}
            description={t("mailp.accounts.empty.description")}
          />
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-2.5">
            {accounts.map((a) => (
              <div key={a.id} className="grid min-w-0 content-start gap-2">
                <AccountCard
                  {...kitProps.accountCard}
                  name={a.name}
                  address={a.address}
                  kind={kindLabel(a)}
                  accent={a.accent}
                  status={
                    !a.enabled
                      ? t("mailp.account.off")
                      : a.syncedAt
                        ? t("mailp.account.synced", { when: when(a.syncedAt, now) })
                        : a.kind === "imap"
                          ? t("mailp.account.never")
                          : undefined
                  }
                  error={accountError(a)}
                  onReconnect={a.error ? () => setEditing(a) : undefined}
                  onRemove={() => {
                    if (window.confirm(t("mailp.account.remove.confirm", { name: a.name })))
                      run(mailAccountsDelete({ id: a.id }))
                  }}
                  menuItems={
                    <>
                      <DropdownMenuItem onSelect={() => setEditing(a)}>{t("mailp.account.menu.edit")}</DropdownMenuItem>
                      {a.kind === "imap" && (
                        <>
                          <DropdownMenuItem onSelect={() => setFolders(a)}>
                            {t("inbox.mail.account.folders")}
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => run(mailAccountsSync({ id: a.id }))}>
                            {t("mailp.account.menu.sync")}
                          </DropdownMenuItem>
                        </>
                      )}
                    </>
                  }
                />
                {a.kind === "imap" && a.folders.length > 0 && (
                  <p className="min-w-0 truncate ps-1 text-xs text-muted-foreground">
                    {t("mailp.account.folders.synced", { folders: a.folders.join(", ") })}
                  </p>
                )}
                {a.missingFolders && a.missingFolders.length > 0 && (
                  <p className="min-w-0 ps-1 text-xs break-words text-warn">
                    {t("mailp.account.folders.missing", { folders: a.missingFolders.join(", ") })}
                  </p>
                )}
                {a.hook && (
                  <CopyField
                    {...kitProps.copyField}
                    label={t("mailp.account.hook.label")}
                    value={`${window.location.origin}${a.hook.path}`}
                    onCopy={copy}
                  />
                )}
              </div>
            ))}
          </div>
        )}
        {accounts.some((a) => a.hook) && (
          <p className="ps-1 text-xs text-muted-foreground">{t("mailp.account.hook.description")}</p>
        )}
      </section>
      {senders.map((a) => (
        <Identity
          key={`${a.id}:${a.displayName}:${a.signature}:${a.sendAs.join(",")}`}
          account={a}
          onSaved={onChanged}
        />
      ))}
      <PolicyGroups accounts={accounts} settings={settings} onError={setError} />
      {editing !== undefined && (
        <AccountEditor
          key={editing?.id ?? "new"}
          account={editing}
          onClose={() => setEditing(undefined)}
          onSaved={onChanged}
        />
      )}
      {folders && <FoldersDialog account={folders} onClose={() => setFolders(undefined)} onSaved={onChanged} />}
    </div>
  )
}
