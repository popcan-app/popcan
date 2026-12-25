import {
  AccountCard,
  Button,
  Callout,
  Checkbox,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  Field,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  Skeleton,
  Switch,
} from "@popcan/ui"
import { Plus } from "lucide-react"
import { useState } from "react"
import {
  mailAccountsCreate,
  mailAccountsDelete,
  mailAccountsSync,
  mailAccountsUpdate,
  type MailAccount,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { errorText } from "../lib/act"
import { when } from "../lib/format"
import type { Settings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { AliasService } from "./mail-alias-service"
import { emptyForm, formOf, formProblem, inputOf, parseIdList, toggleId, type AccountForm } from "./mail-model"
import { accountError, kindLabel, mailIcon, warnIcon } from "./mail-shared"
import { PolicyLink } from "./send-limits"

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
          <h3 className="text-label font-semibold text-muted-foreground">{t("mailp.account.receive.title")}</h3>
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
            <Input maxLength={254} placeholder={t("mailp.account.field.username.placeholder")} {...text("imapUser")} />
          </Field>
          <Field
            label={t("mailp.account.field.password.label")}
            description={editing && account.hasPassword ? t("mailp.account.field.password.keep") : undefined}
          >
            <Input type="password" maxLength={1000} autoComplete="new-password" {...text("password")} />
          </Field>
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
              description={t("mailp.account.field.smtpPassword.same")}
            >
              <Input type="password" maxLength={1000} autoComplete="new-password" {...text("smtpPassword")} />
            </Field>
          </div>
          <Field label={t("mailp.account.field.displayName")}>
            <Input maxLength={200} {...text("displayName")} />
          </Field>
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
  return (
    <>
      <SettingsGroup title={t("inbox.mail.agents.title")}>
        <PolicyLink />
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
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChanged).catch((e: unknown) => setError(errorText(e)))
  }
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
                        : t("mailp.account.never")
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
                      <DropdownMenuItem onSelect={() => run(mailAccountsSync({ id: a.id }))}>
                        {t("mailp.account.menu.sync")}
                      </DropdownMenuItem>
                    </>
                  }
                />
              </div>
            ))}
          </div>
        )}
      </section>
      <AliasService />
      <PolicyGroups accounts={accounts} settings={settings} onError={setError} />
      {editing !== undefined && (
        <AccountEditor
          key={editing?.id ?? "new"}
          account={editing}
          onClose={() => setEditing(undefined)}
          onSaved={onChanged}
        />
      )}
    </div>
  )
}
