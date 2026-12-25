import {
  Button,
  Dialog,
  DialogContent,
  InlineConfirm,
  NewToken,
  PasskeyList,
  PasswordForm,
  SettingsAction,
  SettingsGroup,
  SettingsNote,
  SettingsRow,
  Tag,
  TokenList,
  type CapabilityDef,
  type CreatedToken,
  Switch,
} from "@popcan/ui"
import { Copy, Globe, Plus, Shield } from "lucide-react"
import { useMemo, useState } from "react"
import {
  passkeyAddBegin,
  passkeyAddFinish,
  passkeyDelete,
  passkeysList,
  passwordChange,
  recoveryCodes,
  recoveryCodesNew,
  sessionRevoke,
  sessionsList,
  sessionsRevokeOthers,
  tokensAutonomous,
  tokensCards,
  tokensCreate,
  tokensList,
  tokensRevoke,
  type AdminToken,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy } from "../lib/act"
import { when } from "../lib/format"
import type { Settings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { createPasskey, passkeysAvailable, unlessDismissed } from "../lib/webauthn"
import { Choice, Mono } from "./settings-parts"
import { GitAccess } from "./settings-git"
import { expiryDays, MCP_SCOPE, NEW_TOKEN_MODE, newTokenRequest, splitTokens } from "./settings-model"
import { NewTokenMode, TokenModes } from "./settings-tokens"

export function days(s: Settings, key: string) {
  return (s.def(key)?.options ?? []).map((d) => [d, t("settings.option.days", { count: Number(d) })] as const)
}

export const SCOPES = [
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
  "settings.read",
  "settings.write",
  "shell.read",
  "mcp.use",
  "skills.read",
  "skills.write",
  "skills.draft",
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
  "models.use",
] as const

const RISKY = new Set([
  "stash.read",
  "stash.write",
  "settings.write",
  "backups.write",
  "traffic.read",
  "skills.write",
  "devices.control",
  "devices.shell",
  "net.fetch",
])

export function capabilityDefs(): CapabilityDef[] {
  return SCOPES.map((id) => ({
    id,
    label: t(`settings.panel.scope.${id}`),
    group: id.split(".")[0] ?? id,
    risky: RISKY.has(id),
  }))
}

function Recovery() {
  const state = useQuery("settings-recovery", () => recoveryCodes())
  const [codes, setCodes] = useState<string[] | null>(null)
  const [copied, setCopied] = useState(false)
  const renew = () =>
    attempt(async () => {
      const r = await recoveryCodesNew()
      setCopied(false)
      setCodes(r.codes ?? [])
      state.reload()
    })
  return (
    <SettingsGroup title={t("settings.security.recovery.title")}>
      <SettingsRow
        label={t("settings.security.codes.label")}
        description={
          state.data
            ? t("settings.security.codes.description", { left: state.data.left, total: state.data.total })
            : undefined
        }
      >
        <Button size="sm" onClick={() => void renew()}>
          {t("settings.security.codes.show")}
        </Button>
      </SettingsRow>
      <Dialog open={codes !== null} onOpenChange={(o) => !o && setCodes(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("settings.security.codes.label")}>
          <p className="text-sm text-muted-foreground">{t("settings.panel.security.codes.once")}</p>
          <ol className="grid grid-cols-2 gap-1.5 font-mono text-sm tabular-nums">
            {(codes ?? []).map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ol>
          <div className="flex justify-end gap-2">
            <Button onClick={() => copy((codes ?? []).join("\n"), () => setCopied(true))}>
              <Copy aria-hidden />
              {copied ? t("settings.panel.copied") : t("common.action.copy")}
            </Button>
            <Button variant="primary" onClick={() => setCodes(null)}>
              {t("common.action.done")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </SettingsGroup>
  )
}

export function Security({ s, now }: { s: Settings; now: number }) {
  const passkeys = useQuery("settings-passkeys", () => passkeysList())
  const sessions = useQuery("settings-sessions", () => sessionsList())
  const [adding, setAdding] = useState(false)
  const [pwError, setPwError] = useState<string>()
  const [pwDone, setPwDone] = useState(false)
  const [pwPending, setPwPending] = useState(false)
  const add = async () => {
    setAdding(true)
    await attempt(() =>
      unlessDismissed(async () => {
        const begin = await passkeyAddBegin({ name: t("settings.panel.security.passkeyName") })
        const response = await createPasskey(begin.options)
        await passkeyAddFinish({ ceremony: begin.ceremony, response })
        passkeys.reload()
      }),
    )
    setAdding(false)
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
          onRemove={(id) => void attempt(() => passkeyDelete({ id }).then(passkeys.reload))}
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
              .then(() => {
                setPwDone(true)
                sessions.reload()
              })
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
      <Recovery />
      <SettingsGroup
        title={t("settings.security.signedIn.title")}
        action={
          (sessions.data?.length ?? 0) > 1 ? (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => void attempt(() => sessionsRevokeOthers().then(sessions.reload))}
            >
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
                onConfirm={() => void attempt(() => sessionRevoke({ id: ss.id }).then(sessions.reload))}
              />
            )}
          </SettingsRow>
        ))}
      </SettingsGroup>
      <SettingsGroup title={t("settings.security.sessions.title")}>
        <SettingsRow label={t("settings.security.stay.label")}>
          <Choice
            s={s}
            k="security.sessionDays"
            label={t("settings.security.stay.label")}
            options={days(s, "security.sessionDays")}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.security.reveal.label")}
          description={t("settings.panel.security.reveal.description")}
        >
          <Choice
            s={s}
            k="stash.revealMinutes"
            label={t("settings.panel.security.reveal.label")}
            options={["5", "10", "30", "60"].map(
              (m) => [m, t("settings.panel.minutes", { count: Number(m) })] as const,
            )}
          />
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function tokenRows(list: readonly AdminToken[]) {
  return list.map((x) => ({
    id: x.id,
    name: x.name,
    capabilities: x.scopes,
    lastUsedAt: x.lastUsed ? x.lastUsed * 1000 : null,
    expiresAt: x.expires ? x.expires * 1000 : null,
  }))
}

export function Access({ s, now }: { s: Settings; now: number }) {
  const tokens = useQuery("settings-tokens", () => tokensList())
  const caps: CapabilityDef[] = useMemo(() => capabilityDefs(), [])
  const pictureCaps: CapabilityDef[] = useMemo(
    () => [{ id: "widgets.picture", label: t("settings.panel.scope.widgets.picture"), group: "widgets", risky: false }],
    [],
  )
  const [dialog, setDialog] = useState<null | "mcp" | "api">(null)
  const [mode, setMode] = useState(NEW_TOKEN_MODE)
  const [mcpPicked, setMcpPicked] = useState(false)
  const [created, setCreated] = useState<CreatedToken | null>(null)
  const [pending, setPending] = useState(false)
  const [copied, setCopied] = useState(false)
  const { mcp, api, pictures } = splitTokens(tokens.data ?? [])
  const maxDays = Number(s.get("access.tokenMaxDays")) || 30
  const expiry = expiryDays(maxDays).map((d) => ({ value: String(d), label: t("settings.option.days", { count: d }) }))
  const close = () => {
    setDialog(null)
    setCreated(null)
    setCopied(false)
    tokens.reload()
  }
  const openDialog = (kind: "mcp" | "api") => {
    setMode(NEW_TOKEN_MODE)
    setMcpPicked(kind === "mcp")
    setDialog(kind)
  }
  const list = (rows: readonly AdminToken[], label?: string, capabilities = caps) => (
    <TokenList
      {...kitProps.tokenList}
      label={label}
      tokens={tokenRows(rows)}
      capabilities={capabilities}
      now={now}
      loading={tokens.loading && !tokens.data}
      error={tokens.error ? t("app.error") : undefined}
      onRetry={tokens.reload}
      onRevoke={(id) => void attempt(() => tokensRevoke({ id }).then(tokens.reload))}
      className="rounded-none border-0"
    />
  )
  return (
    <>
      <SettingsGroup title={t("settings.access.mcp.title")}>
        {list(mcp, t("settings.access.mcp.title"))}
        <SettingsAction hint={t("settings.access.mcp.connectHint")}>
          <Button size="sm" onClick={() => openDialog("mcp")}>
            <Plus aria-hidden />
            {t("settings.access.mcp.connect")}
          </Button>
        </SettingsAction>
      </SettingsGroup>
      {mcp.length > 0 && (
        <SettingsGroup title={t("settings.access.autonomous.title")}>
          {mcp.map((x) => (
            <SettingsRow
              key={x.id}
              label={<bdi>{x.name}</bdi>}
              description={t("settings.access.autonomous.description")}
            >
              <Switch
                aria-label={t("settings.access.autonomous.switchLabel", { name: x.name })}
                checked={x.autonomous}
                onCheckedChange={(autonomous) =>
                  void attempt(() => tokensAutonomous({ id: x.id }, { autonomous }).then(tokens.reload))
                }
              />
            </SettingsRow>
          ))}
        </SettingsGroup>
      )}
      {mcp.length > 0 && (
        <SettingsGroup title={t("settings.access.cards.title")}>
          {mcp.map((x) => (
            <SettingsRow key={x.id} label={<bdi>{x.name}</bdi>} description={t("settings.access.cards.description")}>
              <Switch
                aria-label={t("settings.access.cards.switchLabel", { name: x.name })}
                checked={x.cards}
                onCheckedChange={(cards) =>
                  void attempt(() => tokensCards({ id: x.id }, { cards }).then(tokens.reload))
                }
              />
            </SettingsRow>
          ))}
        </SettingsGroup>
      )}
      <SettingsGroup title={t("settings.access.tokens.title")}>
        {list(api)}
        <SettingsAction>
          <Button size="sm" onClick={() => openDialog("api")}>
            <Plus aria-hidden />
            {t("settings.access.tokens.new")}
          </Button>
        </SettingsAction>
      </SettingsGroup>
      {pictures.length > 0 && (
        <SettingsGroup title={t("settings.access.pictures.title")}>
          {list(pictures, t("settings.access.pictures.title"), pictureCaps)}
          <SettingsNote>{t("settings.access.pictures.hint")}</SettingsNote>
        </SettingsGroup>
      )}
      <TokenModes tokens={[...mcp, ...api]} reload={tokens.reload} />
      <SettingsGroup title={t("settings.access.limits.title")}>
        <SettingsRow
          label={t("settings.access.lifetime.label")}
          description={t("settings.access.lifetime.description")}
        >
          <Choice
            s={s}
            k="access.tokenMaxDays"
            label={t("settings.access.lifetime.label")}
            options={days(s, "access.tokenMaxDays")}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.access.origins.label")} description={t("settings.access.origins.description")}>
          <Mono>{s.get("server.origin") || window.location.origin}</Mono>
        </SettingsRow>
      </SettingsGroup>
      <SettingsNote icon={<Shield />}>{t("settings.panel.access.mcpNote")}</SettingsNote>
      <GitAccess s={s} now={now} />
      <Dialog open={dialog !== null} onOpenChange={(o) => !o && close()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={dialog === "mcp" ? t("settings.access.mcp.connect") : t("settings.access.tokens.new")}
        >
          <div className="grid min-w-0 gap-4">
            {!created && <NewTokenMode mode={mode} mcp={mcpPicked} disabled={pending} onChange={setMode} />}
            <NewToken
              {...kitProps.newToken}
              key={dialog ?? ""}
              className="[&_[data-slot=device-scope-picker]]:hidden"
              capabilities={caps}
              devices={[]}
              expiryOptions={expiry}
              defaultValue={{
                name: "",
                capabilities: dialog === "mcp" ? [MCP_SCOPE] : [],
                scope: { mode: "all" },
                expiry: String(expiry.at(-1)?.value ?? maxDays),
              }}
              onValueChange={(v) => setMcpPicked(v.capabilities.includes(MCP_SCOPE))}
              pending={pending}
              created={created}
              secretCopied={copied}
              onCopySecret={(secret) => copy(secret, () => setCopied(true))}
              onCancel={close}
              onDone={close}
              onSubmit={(v) => {
                setPending(true)
                void attempt(async () => {
                  const r = await tokensCreate(newTokenRequest(v, mode, maxDays))
                  setCreated({ name: v.name, secret: r.token })
                }).then(() => setPending(false))
              }}
            />
            {created ? (
              <code
                aria-hidden
                className="rounded-lg bg-hover px-3 py-2 font-mono text-xs [overflow-wrap:anywhere] select-text"
              >
                {created.secret}
              </code>
            ) : null}
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}
