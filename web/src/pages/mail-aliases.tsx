import {
  AliasCard,
  AppIcon,
  Button,
  Callout,
  Checkbox,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  Field,
  Input,
  KpiTile,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Switch,
  Tag,
} from "@popcan/ui"
import { Plus } from "lucide-react"
import { useState } from "react"
import {
  mailAliasesCreate,
  mailAliasesDelete,
  mailAliasesSenders,
  mailAliasesUpdate,
  mailBlockedCreate,
  mailBlockedDelete,
  mailBlockedList,
  type MailAccount,
  type MailAlias,
  type MailAliasList,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy, errorText } from "../lib/act"
import { when } from "../lib/format"
import type { Settings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { aliasPurpose, filterAliases, normalizeDomains, senderBlockValue } from "./mail-model"
import { searchIcon, shieldIcon, warnIcon } from "./mail-shared"

function creatorName(a: MailAlias): string {
  return a.creatorKind === "owner" ? t("inbox.mail.alias.creatorYou") : a.creator
}

export function NewAliasDialog({
  open,
  onOpenChange,
  site: initialSite = "",
  onMade,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  site?: string
  onMade: (a: MailAlias) => void
}) {
  const [site, setSite] = useState(initialSite)
  const [note, setNote] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const make = () => {
    setBusy(true)
    setError(undefined)
    mailAliasesCreate({ site: site.trim(), note: note.trim() })
      .then((a) => {
        onMade(a)
        onOpenChange(false)
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("mailp.alias.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            make()
          }}
        >
          <Field label={t("mailp.alias.new.site.label")}>
            <Input
              value={site}
              maxLength={200}
              dir="auto"
              placeholder={t("mailp.alias.new.site.placeholder")}
              onChange={(e) => setSite(e.target.value)}
            />
          </Field>
          <Field label={t("mailp.alias.new.note")} error={error}>
            <Input value={note} maxLength={200} dir="auto" onChange={(e) => setNote(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={busy}>
              {t("mailp.alias.new.create")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function NoteDialog({ alias, onClose, onSaved }: { alias: MailAlias; onClose: () => void; onSaved: () => void }) {
  const [note, setNote] = useState(alias.note)
  const [error, setError] = useState<string>()
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("inbox.mail.alias.menu.rename")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            mailAliasesUpdate({ id: alias.id }, { note: note.trim() })
              .then(() => {
                onSaved()
                onClose()
              })
              .catch((err: unknown) => setError(errorText(err)))
          }}
        >
          <Field label={t("mailp.alias.new.note")} error={error}>
            <Input value={note} maxLength={200} dir="auto" onChange={(e) => setNote(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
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

export function BlockDialog({
  alias,
  sender,
  onClose,
  onBlocked,
}: {
  alias?: MailAlias
  sender?: string
  onClose: () => void
  onBlocked: () => void
}) {
  const senders = useQuery(`mail:alias-senders:${alias?.id ?? ""}`, () =>
    alias ? mailAliasesSenders({ id: alias.id }) : Promise.resolve([]),
  )
  const [picked, setPicked] = useState(sender ?? "")
  const [domain, setDomain] = useState(false)
  const [error, setError] = useState<string>()
  const list = senders.data ?? []
  const block = () => {
    setError(undefined)
    mailBlockedCreate({ sender: senderBlockValue(picked, domain) })
      .then(() => {
        onBlocked()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("inbox.mail.alias.menu.block")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            block()
          }}
        >
          <p className="text-sm text-muted-foreground">{t("mailp.block.description")}</p>
          {alias && list.length === 0 && !senders.loading && (
            <p className="text-xs text-muted-foreground">{t("mailp.block.none")}</p>
          )}
          {list.length > 0 && (
            <div className="flex min-w-0 flex-wrap gap-1.5">
              {list.map((s) => (
                <Button
                  key={s.address}
                  type="button"
                  size="sm"
                  variant={picked === s.address ? "primary" : "secondary"}
                  onClick={() => setPicked(s.address)}
                >
                  <bdi className="min-w-0 truncate font-mono">{s.address}</bdi>
                  <span className="text-muted-foreground tabular-nums">{s.mails}</span>
                </Button>
              ))}
            </div>
          )}
          <Field label={t("mailp.block.address")} error={error}>
            <Input
              value={picked}
              maxLength={320}
              dir="ltr"
              className="font-mono"
              onChange={(e) => setPicked(e.target.value)}
            />
          </Field>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={domain} onCheckedChange={(v) => setDomain(v === true)} />
            {t("mailp.block.domain")}
          </label>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="danger" disabled={!picked.trim()}>
              {t("inbox.mail.alias.menu.block")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ManageDialog({ settings, onClose }: { settings: Settings; onClose: () => void }) {
  const [domains, setDomains] = useState(settings.get("mail.aliasDomains"))
  const [listen, setListen] = useState(settings.get("mail.smtpListen"))
  const [error, setError] = useState<string>()
  const save = () => {
    setError(undefined)
    Promise.all([
      settings.put("mail.aliasDomains", normalizeDomains(domains)),
      settings.put("mail.smtpListen", listen.trim()),
    ])
      .then(onClose)
      .catch((e: unknown) => setError(errorText(e)))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("mailp.aliases.manage.title")} className="max-w-xl">
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            save()
          }}
        >
          <Field
            label={t("mailp.aliases.manage.domains.label")}
            description={t("mailp.aliases.manage.domains.description")}
          >
            <Input
              value={domains}
              maxLength={1000}
              dir="ltr"
              placeholder="alias.example"
              className="font-mono"
              onChange={(e) => setDomains(e.target.value)}
            />
          </Field>
          <Field
            label={t("mailp.aliases.manage.smtp.label")}
            description={t("mailp.aliases.manage.smtp.description")}
            error={error}
          >
            <Input
              value={listen}
              maxLength={100}
              dir="ltr"
              placeholder=":2525"
              className="font-mono"
              onChange={(e) => setListen(e.target.value)}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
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

function AliasRow({
  a,
  now,
  copied,
  onCopy,
  onChanged,
  onShowMail,
  onRename,
  onBlock,
  onError,
}: {
  a: MailAlias
  now: number
  copied: boolean
  onCopy: () => void
  onChanged: () => void
  onShowMail: () => void
  onRename: () => void
  onBlock: () => void
  onError: (e: string) => void
}) {
  const purpose = aliasPurpose(a)
  const run = (p: Promise<unknown>) => {
    p.then(onChanged).catch((e: unknown) => onError(errorText(e)))
  }
  return (
    <AliasCard
      {...kitProps.aliasCard}
      address={a.address}
      purpose={purpose ? t("inbox.mail.alias.purpose", { site: purpose }) : undefined}
      detail={t("inbox.mail.alias.detail", { made: a.created * 1000, creator: creatorName(a) })}
      icon={a.site ? <AppIcon name={a.site} size="sm" /> : undefined}
      mails={a.mails}
      last={a.last ? when(a.last, now) : undefined}
      enabled={a.enabled}
      onEnabledChange={(on) => run(mailAliasesUpdate({ id: a.id }, { enabled: on }))}
      onCopy={onCopy}
      copied={copied}
      warning={a.leaks > 0 ? t("inbox.mail.alias.unexpectedSenders", { count: a.leaks }) : undefined}
      onRemove={() => {
        if (window.confirm(t("mailp.alias.remove.confirm", { address: a.address })))
          run(mailAliasesDelete({ id: a.id }))
      }}
      menuItems={
        <>
          <DropdownMenuItem onSelect={onShowMail}>{t("inbox.mail.alias.menu.showMail")}</DropdownMenuItem>
          <DropdownMenuItem onSelect={onRename}>{t("inbox.mail.alias.menu.rename")}</DropdownMenuItem>
          <DropdownMenuItem onSelect={onBlock}>{t("inbox.mail.alias.menu.block")}</DropdownMenuItem>
        </>
      }
    />
  )
}

export function AliasesTab({
  data,
  accounts,
  settings,
  onChanged,
  onShowMail,
}: {
  data: MailAliasList
  accounts: readonly MailAccount[]
  settings: Settings
  onChanged: () => void
  onShowMail: (aliasId: string) => void
}) {
  const now = useNow(60_000)
  const [query, setQuery] = useState("")
  const [error, setError] = useState<string>()
  const [made, setMade] = useState<MailAlias>()
  const [copied, setCopied] = useState<string>()
  const [dialog, setDialog] = useState<
    | { kind: "new" }
    | { kind: "manage" }
    | { kind: "rename"; alias: MailAlias }
    | { kind: "block"; alias: MailAlias }
    | undefined
  >()
  const blocked = useQuery("mail:blocked", () => mailBlockedList())
  const shown = filterAliases(data.items, query)
  const listen = settings.get("mail.smtpListen")
  const ready = data.domains.length > 0
  const refresh = () => {
    onChanged()
    blocked.reload()
  }
  const setSetting = (key: string, value: string) =>
    settings
      .put(key, value)
      .then(onChanged)
      .catch((e: unknown) => setError(errorText(e)))
  const naming = [
    { value: "site", label: t("inbox.mail.aliases.agents.naming.siteRandom") },
    { value: "words", label: t("inbox.mail.aliases.agents.naming.randomWords") },
    { value: "letters", label: t("inbox.mail.aliases.agents.naming.randomLetters") },
  ]
  const leaks = [
    { value: "ask", label: t("inbox.mail.aliases.agents.leak.ask") },
    { value: "auto", label: t("inbox.mail.aliases.agents.leak.auto") },
    { value: "never", label: t("inbox.mail.aliases.agents.leak.never") },
  ]
  const mailboxes = [
    { value: "auto", label: t("mailp.aliases.forward.auto") },
    ...accounts.filter((a) => a.enabled).map((a) => ({ value: a.id, label: a.address })),
  ]
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <SettingsGroup>
        <SettingsRow
          icon={shieldIcon}
          label={t("mailp.aliases.service.name")}
          description={
            ready
              ? t("mailp.aliases.service.description", {
                  domains: data.domains.join(", "),
                  listen: listen || "-",
                  smtp: listen ? "on" : "off",
                })
              : t("mailp.aliases.service.none")
          }
        >
          {ready ? (
            <Tag tone="ok">{t("inbox.mail.aliases.service.connected")}</Tag>
          ) : (
            <Tag>{t("mailp.aliases.service.off")}</Tag>
          )}
          <Button size="sm" onClick={() => setDialog({ kind: "manage" })}>
            {t("common.action.manage")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-2.5">
        <KpiTile {...kitProps.kpiTile} label={t("inbox.mail.aliases.kpi.aliases")} value={data.total} tone="agent" />
        <KpiTile
          {...kitProps.kpiTile}
          label={t("inbox.mail.aliases.kpi.forwarded")}
          value={data.forwarded}
          tone="primary"
        />
        <KpiTile {...kitProps.kpiTile} label={t("inbox.mail.aliases.kpi.leaked")} value={data.leaked} tone="danger" />
        <KpiTile {...kitProps.kpiTile} label={t("inbox.mail.aliases.kpi.blocked")} value={data.blockedWeek} />
      </div>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      {made && (
        <Callout tone="success" icon={shieldIcon} title={t("mailp.alias.made", { address: made.address })}>
          <Button size="sm" onClick={() => copy(made.address)}>
            {t("common.action.copy")}
          </Button>
        </Callout>
      )}
      <SettingsGroup
        title={t("inbox.mail.aliases.title")}
        action={
          <>
            <Input
              variant="search"
              aria-label={t("inbox.mail.aliases.find.label")}
              placeholder={t("inbox.mail.aliases.find.placeholder")}
              start={searchIcon}
              value={query}
              maxLength={200}
              onChange={(e) => setQuery(e.target.value)}
              className="w-52 max-w-full"
            />
            <Button
              size="sm"
              variant="primary"
              disabled={!ready}
              title={ready ? undefined : t("mailp.alias.noDomain")}
              onClick={() => setDialog({ kind: "new" })}
            >
              <Plus aria-hidden />
              {t("inbox.mail.aliases.new")}
            </Button>
          </>
        }
      >
        {shown.length ? (
          shown.map((a) => (
            <AliasRow
              key={a.id}
              a={a}
              now={now}
              copied={copied === a.id}
              onCopy={() => {
                copy(a.address)
                setCopied(a.id)
              }}
              onChanged={refresh}
              onShowMail={() => onShowMail(a.id)}
              onRename={() => setDialog({ kind: "rename", alias: a })}
              onBlock={() => setDialog({ kind: "block", alias: a })}
              onError={setError}
            />
          ))
        ) : data.items.length ? (
          <Empty
            icon={shieldIcon}
            title={t("inbox.mail.aliases.empty.title")}
            description={t("inbox.mail.aliases.empty.description")}
          />
        ) : (
          <Empty
            icon={shieldIcon}
            title={t("mailp.aliases.none.title")}
            description={ready ? t("mailp.aliases.none.description") : t("mailp.alias.noDomain")}
          />
        )}
      </SettingsGroup>
      <SettingsGroup title={t("inbox.mail.aliases.agents.title")}>
        <SettingsRow
          label={t("inbox.mail.aliases.agents.everySignUp.label")}
          description={t("inbox.mail.aliases.agents.everySignUp.description")}
        >
          <Switch
            aria-label={t("inbox.mail.aliases.agents.everySignUp.label")}
            checked={data.perSignup}
            onCheckedChange={(v) => setSetting("mail.aliasPerSignup", String(v))}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.mail.aliases.agents.naming.label")}>
          <SettingsSelect
            label={t("inbox.mail.aliases.agents.naming.label")}
            value={data.naming}
            options={naming}
            onValueChange={(v) => setSetting("mail.aliasNaming", v)}
          />
        </SettingsRow>
        <SettingsRow
          label={t("inbox.mail.aliases.agents.leak.label")}
          description={t("inbox.mail.aliases.agents.leak.description")}
        >
          <SettingsSelect
            label={t("inbox.mail.aliases.agents.leak.aria")}
            value={data.leaks}
            options={leaks}
            onValueChange={(v) => setSetting("mail.aliasLeaks", v)}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.mail.aliases.agents.forward.label")}>
          <SettingsSelect
            label={t("inbox.mail.aliases.agents.forward.aria")}
            value={data.mailbox || "auto"}
            options={mailboxes}
            onValueChange={(v) => setSetting("mail.aliasMailbox", v === "auto" ? "" : v)}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("mailp.blocked.title")}>
        {(blocked.data ?? []).length === 0 ? (
          <p className="px-3 py-2 text-xs text-muted-foreground">{t("mailp.blocked.empty")}</p>
        ) : (
          (blocked.data ?? []).map((b) => (
            <SettingsRow
              key={b.sender}
              label={<bdi className="min-w-0 truncate font-mono">{b.sender}</bdi>}
              description={t("mailp.blocked.hits", { count: b.hits })}
            >
              <Button
                size="sm"
                onClick={() =>
                  mailBlockedDelete({ sender: b.sender })
                    .then(refresh)
                    .catch((e: unknown) => setError(errorText(e)))
                }
              >
                {t("mailp.blocked.unblock")}
              </Button>
            </SettingsRow>
          ))
        )}
      </SettingsGroup>
      {dialog?.kind === "new" && (
        <NewAliasDialog
          open
          onOpenChange={(o) => !o && setDialog(undefined)}
          onMade={(a) => {
            setMade(a)
            refresh()
          }}
        />
      )}
      {dialog?.kind === "manage" && (
        <ManageDialog
          settings={settings}
          onClose={() => {
            setDialog(undefined)
            refresh()
          }}
        />
      )}
      {dialog?.kind === "rename" && (
        <NoteDialog alias={dialog.alias} onClose={() => setDialog(undefined)} onSaved={refresh} />
      )}
      {dialog?.kind === "block" && (
        <BlockDialog alias={dialog.alias} onClose={() => setDialog(undefined)} onBlocked={refresh} />
      )}
    </div>
  )
}
