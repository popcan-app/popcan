import {
  AppearancePanel,
  Button,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  NewToken,
  PasskeyList,
  PasswordForm,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsAction,
  SettingsGroup,
  SettingsLayout,
  SettingsNote,
  SettingsRow,
  Switch,
  Tag,
  TokenList,
  type CapabilityDef,
  type CreatedToken,
  type SettingsSectionItem,
} from "@popcan/ui"
import type { LookId } from "@popcan/tokens/looks"
import {
  Box,
  Download,
  Eye,
  Globe,
  HardDrive,
  HardDriveDownload,
  KeyRound,
  Link,
  Plug,
  Plus,
  Search,
  Settings as SettingsGlyph,
  Shield,
  Stethoscope,
  TriangleAlert,
  Wand,
} from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  passkeyAddBegin,
  passkeyAddFinish,
  passkeyDelete,
  passkeysList,
  passwordChange,
  sessionRevoke,
  sessionsList,
  sessionsRevokeOthers,
  systemAbout,
  systemDoctor,
  systemReset,
  tokensCreate,
  tokensList,
  tokensRevoke,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { download } from "../lib/download"
import { bytes, dateTime, when } from "../lib/format"
import { resolveLook, syncLook } from "../lib/look"
import { navigate } from "../lib/router"
import { dailyAt, useSettings, type Settings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { createPasskey, passkeysAvailable } from "../lib/webauthn"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { useShellStatus } from "../shell/status"
import { kitProps } from "../i18n/kit.gen"

type CategoryId = "general" | "appearance" | "security" | "access" | "link" | "storage" | "danger" | "about"

interface Category extends SettingsSectionItem {
  id: CategoryId
  keywords: string
  intro?: string
}

function categories(): Category[] {
  return [
    {
      id: "general",
      label: t("settings.nav.general.label"),
      icon: <SettingsGlyph />,
      keywords: t("settings.nav.general.keywords"),
    },
    {
      id: "appearance",
      label: t("settings.nav.appearance.label"),
      icon: <Wand />,
      keywords: t("settings.nav.appearance.keywords"),
      intro: t("settings.panel.appearance.intro"),
    },
    {
      id: "security",
      label: t("settings.nav.security.label"),
      icon: <Shield />,
      keywords: t("settings.nav.security.keywords"),
    },
    {
      id: "access",
      label: t("settings.nav.access.label"),
      icon: <Plug />,
      keywords: t("settings.nav.access.keywords"),
      intro: t("settings.panel.access.intro"),
    },
    {
      id: "link",
      label: t("settings.panel.nav.link.label"),
      icon: <Link />,
      keywords: t("settings.panel.nav.link.keywords"),
    },
    {
      id: "storage",
      label: t("settings.nav.storage.label"),
      icon: <Box />,
      keywords: t("settings.nav.storage.keywords"),
    },
    {
      id: "danger",
      label: t("settings.nav.danger.label"),
      icon: <TriangleAlert />,
      iconTone: "danger",
      keywords: t("settings.nav.danger.keywords"),
    },
    { id: "about", label: t("settings.nav.about.label"), icon: <Box />, keywords: t("settings.nav.about.keywords") },
  ]
}

const SCOPES = [
  "inbox.read",
  "inbox.write",
  "stash.read",
  "stash.write",
  "wallet.read",
  "wallet.write",
  "backups.read",
  "backups.write",
  "contacts.read",
  "contacts.write",
  "calendar.read",
  "calendar.write",
  "widgets.read",
  "widgets.write",
  "link.read",
  "link.write",
  "network.read",
  "network.write",
  "traffic.read",
  "traffic.write",
  "servers.read",
  "servers.write",
  "settings.read",
  "settings.write",
  "shell.read",
  "mcp.use",
  "skills.read",
  "skills.write",
  "skills.run",
  "tasks.read",
  "tasks.write",
  "tasks.run",
  "agent.read",
  "agent.chat",
  "usage.read",
  "data.read",
  "data.write",
  "devices.read",
  "devices.control",
  "devices.shell",
  "net.fetch",
  "sandbox.exec",
] as const

const RISKY = new Set([
  "stash.read",
  "stash.write",
  "settings.write",
  "backups.write",
  "traffic.read",
  "servers.write",
  "skills.write",
  "devices.control",
  "devices.shell",
  "net.fetch",
  "sandbox.exec",
])

function capabilityDefs(): CapabilityDef[] {
  return SCOPES.map((id) => ({
    id,
    label: t(`settings.panel.scope.${id}`),
    group: id.split(".")[0] ?? id,
    risky: RISKY.has(id),
  }))
}

function Muted({ children }: { children: ReactNode }) {
  return <span className="min-w-0 text-sm text-muted-foreground">{children}</span>
}

function Mono({ children }: { children: ReactNode }) {
  return <code className="min-w-0 font-mono text-xs [overflow-wrap:anywhere]">{children}</code>
}

function TextSetting({ s, k, label, placeholder }: { s: Settings; k: string; label: string; placeholder?: string }) {
  const value = s.get(k)
  return (
    <Input
      aria-label={label}
      key={value}
      defaultValue={value}
      placeholder={placeholder}
      disabled={!s.ready}
      className="w-60 max-w-full"
      onBlur={(e) => {
        const next = e.currentTarget.value.trim()
        if (next !== value) void s.put(k, next)
      }}
    />
  )
}

function Toggle({ s, k, label, disabled }: { s: Settings; k: string; label: string; disabled?: boolean }) {
  return (
    <Switch
      aria-label={label}
      checked={s.get(k) === "true"}
      disabled={!s.ready || disabled}
      onCheckedChange={(on) => void s.put(k, on ? "true" : "false")}
    />
  )
}

function Choice({ s, k, label, options }: { s: Settings; k: string; label: string; options: [string, string][] }) {
  const value = s.get(k)
  const all: [string, string][] = options.some(([v]) => v === value) || !value ? options : [[value, value], ...options]
  return (
    <Select value={value} disabled={!s.ready} onValueChange={(v) => void s.put(k, v)}>
      <SelectTrigger aria-label={label} className="w-40" />
      <SelectContent>
        {all.map(([v, text]) => (
          <SelectItem key={v} value={v}>
            {text}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function General({ s }: { s: Settings }) {
  return (
    <>
      <SettingsGroup title={t("settings.general.server.title")}>
        <SettingsRow label={t("settings.general.name.label")} description={t("settings.general.name.description")}>
          <TextSetting s={s} k="server.name" label={t("settings.general.name.aria")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.network.publicAddress.label")}
          description={t("settings.network.publicAddress.description")}
        >
          <TextSetting
            s={s}
            k="server.origin"
            label={t("settings.network.publicAddress.label")}
            placeholder="https://popcan.example.com"
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.general.region.title")}>
        <SettingsRow
          label={t("settings.general.language.label")}
          description={t("settings.panel.general.languageNote")}
        >
          <Muted>English</Muted>
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function Appearance({ s }: { s: Settings }) {
  const setting = s.get("appearance.look") || "system"
  const dark = window.matchMedia("(prefers-color-scheme: dark)").matches
  const set = (v: string) => {
    syncLook(v)
    void s.put("appearance.look", v)
  }
  return (
    <SettingsGroup title={t("settings.appearance.look.title")}>
      <AppearancePanel
        {...kitProps.appearancePanel}
        className="p-3"
        look={resolveLook(setting, dark)}
        onLookChange={(next: LookId) => set(next)}
        followSystem={setting === "system"}
        onFollowSystemChange={(on) => set(on ? "system" : resolveLook("system", dark))}
        followSystemLabel={t("settings.appearance.followSystem.label")}
        followSystemDescription={t("settings.appearance.followSystem.description")}
        lookLabel={null}
        looksLabel={t("settings.appearance.look.label")}
        disabled={!s.ready}
      />
    </SettingsGroup>
  )
}

function Security({ s, now }: { s: Settings; now: number }) {
  const passkeys = useQuery("settings-passkeys", () => passkeysList())
  const sessions = useQuery("settings-sessions", () => sessionsList())
  const [adding, setAdding] = useState(false)
  const [pwError, setPwError] = useState<string>()
  const [pwDone, setPwDone] = useState(false)
  const [pwPending, setPwPending] = useState(false)
  const add = async () => {
    setAdding(true)
    try {
      const begin = await passkeyAddBegin({ name: t("settings.panel.security.passkeyName") })
      const response = await createPasskey(begin.options)
      await passkeyAddFinish({ ceremony: begin.ceremony, response })
    } catch {
      // the browser dialog was dismissed or the ceremony failed; the list stays as it was
    }
    setAdding(false)
    passkeys.reload()
  }
  return (
    <>
      <SettingsGroup title={t("settings.security.passkeys.title")}>
        <PasskeyList
          {...kitProps.passkeyList}
          passkeys={(passkeys.data ?? []).map((p) => ({
            id: p.id,
            name: p.name,
            createdAt: p.created * 1000,
            lastUsedAt: p.lastUsed ? p.lastUsed * 1000 : null,
          }))}
          now={now}
          loading={passkeys.loading && !passkeys.data}
          error={passkeys.error ? t("app.error") : undefined}
          onRetry={passkeys.reload}
          onAdd={passkeysAvailable() ? () => void add() : undefined}
          adding={adding}
          onRemove={(id) => void passkeyDelete({ id }).then(passkeys.reload)}
          text={{
            ...kitProps.passkeyList.text,
            remove: t("settings.revoke.label"),
            removeQuestion: (name) => t("settings.revoke.question", { name }),
          }}
          className="rounded-none border-0"
        />
      </SettingsGroup>
      <SettingsGroup title={t("settings.panel.security.password.title")}>
        <PasswordForm
          {...kitProps.passwordForm}
          className="p-3"
          minLength={10}
          maxLength={1024}
          pending={pwPending}
          errors={pwError ? { current: pwError } : undefined}
          success={pwDone ? t("settings.panel.security.password.done") : undefined}
          onSubmit={(v) => {
            setPwPending(true)
            setPwError(undefined)
            setPwDone(false)
            passwordChange(v)
              .then(() => setPwDone(true))
              .catch((e: unknown) =>
                setPwError(
                  e instanceof ApiError && e.status < 500
                    ? t("settings.panel.security.password.wrong")
                    : t("app.error"),
                ),
              )
              .finally(() => setPwPending(false))
          }}
        />
      </SettingsGroup>
      <SettingsGroup
        title={t("settings.security.signedIn.title")}
        action={
          (sessions.data?.length ?? 0) > 1 ? (
            <Button size="sm" variant="ghost" onClick={() => void sessionsRevokeOthers().then(sessions.reload)}>
              {t("settings.security.signedIn.signOutOthers")}
            </Button>
          ) : undefined
        }
      >
        {(sessions.data ?? []).map((ss) => (
          <SettingsRow
            key={ss.id}
            icon={<Globe />}
            label={<bdi className="truncate">{ss.userAgent || t("settings.panel.security.unknownBrowser")}</bdi>}
            description={
              ss.current ? (
                <span className="inline-flex min-w-0 flex-wrap items-center gap-1">
                  <Tag size="sm" tone="ok">
                    {t("settings.security.thisBrowser.current")}
                  </Tag>
                  {t("settings.panel.security.since", { time: when(ss.created, now) })}
                </span>
              ) : (
                t("settings.panel.security.since", { time: when(ss.created, now) })
              )
            }
          >
            {ss.current ? null : (
              <InlineConfirm
                {...kitProps.inlineConfirm}
                label={t("settings.revoke.label")}
                question={t("settings.revoke.question", { name: ss.userAgent || ss.id })}
                confirmLabel={t("settings.revoke.label")}
                onConfirm={() => void sessionRevoke({ id: ss.id }).then(sessions.reload)}
              />
            )}
          </SettingsRow>
        ))}
      </SettingsGroup>
      <SettingsGroup title={t("settings.security.sessions.title")}>
        <SettingsRow
          label={t("settings.panel.security.reveal.label")}
          description={t("settings.panel.security.reveal.description")}
        >
          <Choice
            s={s}
            k="stash.revealMinutes"
            label={t("settings.panel.security.reveal.label")}
            options={["5", "10", "30", "60"].map((m) => [m, t("settings.panel.minutes", { count: Number(m) })])}
          />
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function Access({ now }: { now: number }) {
  const tokens = useQuery("settings-tokens", () => tokensList())
  const caps = useMemo(() => capabilityDefs(), [])
  const [open, setOpen] = useState(false)
  const [created, setCreated] = useState<CreatedToken | null>(null)
  const [pending, setPending] = useState(false)
  const [copied, setCopied] = useState(false)
  const live = (tokens.data ?? []).filter((x) => !x.revoked)
  const close = () => {
    setOpen(false)
    setCreated(null)
    setCopied(false)
    tokens.reload()
  }
  return (
    <>
      <SettingsGroup title={t("settings.access.tokens.title")}>
        <TokenList
          {...kitProps.tokenList}
          tokens={live.map((x) => ({
            id: x.id,
            name: x.name,
            capabilities: x.scopes,
            lastUsedAt: x.lastUsed ? x.lastUsed * 1000 : null,
            expiresAt: null,
          }))}
          capabilities={caps}
          now={now}
          loading={tokens.loading && !tokens.data}
          error={tokens.error ? t("app.error") : undefined}
          onRetry={tokens.reload}
          onRevoke={(id) => void tokensRevoke({ id }).then(tokens.reload)}
          className="rounded-none border-0"
        />
        <SettingsAction>
          <Button size="sm" onClick={() => setOpen(true)}>
            <Plus aria-hidden />
            {t("settings.access.tokens.new")}
          </Button>
        </SettingsAction>
      </SettingsGroup>
      <SettingsNote icon={<Shield />}>{t("settings.panel.access.mcpNote")}</SettingsNote>
      <Dialog open={open} onOpenChange={(o) => !o && close()}>
        <DialogContent {...kitProps.dialogContent} title={t("settings.access.tokens.new")}>
          <NewToken
            {...kitProps.newToken}
            capabilities={caps}
            devices={[]}
            expiryOptions={[{ value: "never", label: t("settings.panel.access.never") }]}
            defaultValue={{ name: "", capabilities: [], scope: { mode: "all" }, expiry: "never" }}
            pending={pending}
            created={created}
            secretCopied={copied}
            onCopySecret={(secret) => void navigator.clipboard.writeText(secret).then(() => setCopied(true))}
            onCancel={close}
            onDone={close}
            onSubmit={(v) => {
              setPending(true)
              tokensCreate({ name: v.name, scopes: [...v.capabilities] })
                .then((r) => setCreated({ name: v.name, secret: r.token }))
                .catch(() => undefined)
                .finally(() => setPending(false))
            }}
          />
        </DialogContent>
      </Dialog>
    </>
  )
}

function PopcanLink({ s }: { s: Settings }) {
  const on = s.get("link.enabled") === "true"
  return (
    <>
      <SettingsNote icon={<Eye />}>{t("settings.panel.link.note")}</SettingsNote>
      <SettingsGroup title={t("settings.panel.link.title")}>
        <SettingsRow label={t("settings.panel.link.enabled.label")} description={<Mono>{s.get("link.portal")}</Mono>}>
          <Toggle s={s} k="link.enabled" label={t("settings.panel.link.enabled.label")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.news.label")}
          description={t("settings.panel.link.news.description")}
        >
          <Toggle s={s} k="link.news" label={t("settings.panel.link.news.label")} disabled={!on} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.achievements.label")}
          description={t("settings.panel.link.achievements.description")}
        >
          <Toggle s={s} k="link.achievements" label={t("settings.panel.link.achievements.label")} disabled={!on} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.relay.label")}
          description={t("settings.panel.link.relay.description")}
        >
          <Toggle s={s} k="link.relay" label={t("settings.panel.link.relay.label")} disabled={!on} />
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function Storage({ s }: { s: Settings }) {
  const about = useQuery("settings-about", () => systemAbout())
  const free = useShellStatus().data?.freeBytes
  const time = dailyAt(s.get("backups.schedule"))
  return (
    <>
      <SettingsGroup title={t("settings.panel.storage.disk.title")}>
        <SettingsRow icon={<HardDrive />} label={t("settings.panel.storage.free.label")}>
          <span className="text-sm tabular-nums">{free === undefined ? "—" : bytes(free)}</span>
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.storage.db.label")}
          description={<Mono>{about.data?.dataDir ?? ""}</Mono>}
        >
          <span className="text-sm tabular-nums">{about.data ? bytes(about.data.dbBytes) : "—"}</span>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.storage.backups")}>
        <SettingsRow
          icon={<HardDriveDownload />}
          label={t("backups.settings.schedule.automatic")}
          description={
            time ? t("backups.settings.schedule.timeValue", { time }) : <Mono>{s.get("backups.schedule")}</Mono>
          }
        >
          <Button size="sm" onClick={() => navigate("/backups")}>
            {t("common.action.open")}
          </Button>
        </SettingsRow>
        <SettingsRow label={t("backups.keep.label")}>
          <span className="text-sm tabular-nums">{s.get("backups.keep")}</span>
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function Danger({ guarded }: { guarded: (fn: () => Promise<void>) => Promise<void> }) {
  const [open, setOpen] = useState(false)
  const [word, setWord] = useState("")
  return (
    <>
      <SettingsGroup title={t("settings.danger.export.title")}>
        <SettingsRow
          label={t("settings.danger.export.label")}
          description={t("settings.panel.danger.export.description")}
        >
          <Button
            size="sm"
            onClick={() => void guarded(() => download("/api/v1/system/export", "popcan-export.tar.gz"))}
          >
            <Download aria-hidden />
            {t("settings.danger.export.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.danger.zone.title")} tone="danger">
        <SettingsRow
          label={t("settings.danger.reset.label")}
          description={t("settings.panel.danger.reset.description")}
        >
          <Button size="sm" variant="danger" onClick={() => setOpen(true)}>
            {t("settings.danger.reset.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent {...kitProps.dialogContent} title={t("settings.danger.reset.label")}>
          <p className="text-sm text-muted-foreground">{t("settings.panel.danger.reset.warning")}</p>
          <Field label={t("settings.panel.danger.reset.type")}>
            <Input value={word} onChange={(e) => setWord(e.currentTarget.value)} autoComplete="off" />
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setOpen(false)}>{t("common.action.cancel")}</Button>
            <Button
              variant="danger"
              disabled={word !== "reset"}
              onClick={() =>
                void guarded(async () => {
                  await systemReset({ confirm: word })
                  window.location.assign("/")
                })
              }
            >
              {t("settings.danger.reset.label")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

function About() {
  const about = useQuery("settings-about", () => systemAbout())
  const doctor = useQuery("settings-doctor", () => systemDoctor())
  const a = about.data
  return (
    <>
      <div className="grid min-w-0 justify-items-center gap-0.5 rounded-lg border border-border bg-surface p-5.5 text-center">
        <span
          aria-hidden
          className="mb-1.5 grid size-11 place-items-center rounded-xl bg-brand text-brand-foreground [&_svg]:size-5"
        >
          <Box />
        </span>
        <b className="text-base font-semibold">popcan</b>
        <span className="text-sm text-muted-foreground tabular-nums">{a?.version ?? "—"}</span>
        <span className="text-sm text-muted-foreground">{t("settings.about.tagline")}</span>
      </div>
      <SettingsGroup title={t("settings.about.details.title")}>
        <SettingsRow label={t("settings.panel.about.runtime")}>
          <Mono>{a ? `${a.go} · ${a.os}/${a.arch}` : ""}</Mono>
        </SettingsRow>
        <SettingsRow label={t("settings.panel.about.started")}>
          <span className="text-sm tabular-nums">{a ? dateTime(a.started) : ""}</span>
        </SettingsRow>
        <SettingsRow label={t("settings.panel.about.schema")}>
          <span className="text-sm tabular-nums">{a?.migration ?? ""}</span>
        </SettingsRow>
        <SettingsRow label={t("settings.about.support.label")}>
          <Button size="sm" onClick={() => navigate("/support")}>
            {t("settings.about.support.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.panel.about.doctor.title")}>
        {(doctor.data ?? []).map((c) => (
          <SettingsRow
            key={c.id}
            icon={<Stethoscope />}
            iconTone={c.status === "ok" ? "ok" : c.status === "warn" ? "warn" : "danger"}
            label={t(`settings.panel.doctor.${c.id}`)}
            description={c.detail}
          >
            <Tag size="sm" tone={c.status === "ok" ? "ok" : c.status === "warn" ? "warn" : "danger"}>
              {t(`settings.panel.doctor.status.${c.status}`)}
            </Tag>
          </SettingsRow>
        ))}
        {doctor.data?.length === 0 ? <SettingsRow label={t("settings.panel.about.doctor.none")} /> : null}
      </SettingsGroup>
    </>
  )
}

function Body({
  id,
  s,
  now,
  guarded,
}: {
  id: CategoryId
  s: Settings
  now: number
  guarded: (fn: () => Promise<void>) => Promise<void>
}) {
  switch (id) {
    case "general":
      return <General s={s} />
    case "appearance":
      return <Appearance s={s} />
    case "security":
      return <Security s={s} now={now} />
    case "access":
      return <Access now={now} />
    case "link":
      return <PopcanLink s={s} />
    case "storage":
      return <Storage s={s} />
    case "danger":
      return <Danger guarded={guarded} />
    default:
      return <About />
  }
}

function matches(c: Category, query: string) {
  const needle = query.trim().toLowerCase()
  return !needle || `${c.label} ${c.keywords}`.toLowerCase().includes(needle)
}

export default function Page({ match }: RouteProps) {
  const now = useNow(60_000)
  const s = useSettings()
  const [query, setQuery] = useState("")
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const [error, setError] = useState<string>()
  const all = useMemo(() => categories(), [])
  const visible = all.filter((c) => matches(c, query))
  const tab = match.params.tab ?? "general"
  const current = visible.find((c) => c.id === tab) ?? visible[0]
  const guarded = async (fn: () => Promise<void>) => {
    setError(undefined)
    try {
      await fn()
    } catch (e) {
      if (needsReauth(e)) setReauth(() => () => void guarded(fn))
      else setError(t("app.error"))
    }
  }
  const links = [
    { id: "backups", label: t("settings.links.backups"), icon: <HardDriveDownload /> },
    { id: "stash", label: t("settings.links.vault"), icon: <KeyRound /> },
  ]
  return (
    <PageShell
      section="settings"
      subtitle={t("settings.panel.page.subtitle")}
      status={t("settings.page.status", { count: all.length })}
    >
      <SettingsLayout
        {...kitProps.settingsLayout}
        className="h-full"
        sections={visible}
        value={current?.id ?? ""}
        onValueChange={(id) => navigate(`/settings/${id}`)}
        search={
          <Input
            aria-label={t("settings.search.label")}
            placeholder={t("settings.search.label")}
            type="search"
            variant="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            start={<Search aria-hidden />}
          />
        }
        emptyNav={t("settings.nav.empty")}
        description={current?.intro}
        links={links}
        linksLabel={t("settings.links.label")}
        onLinkClick={(id) => navigate(`/${id}`)}
      >
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        ) : null}
        {current ? (
          <Body id={current.id} s={s} now={now} guarded={guarded} />
        ) : (
          <p className="text-sm text-muted-foreground">{t("settings.nav.emptyBody", { query })}</p>
        )}
      </SettingsLayout>
      <Reauth
        open={reauth !== null}
        onOpenChange={(o) => !o && setReauth(null)}
        onDone={() => {
          const r = reauth
          setReauth(null)
          r?.()
        }}
      />
    </PageShell>
  )
}
