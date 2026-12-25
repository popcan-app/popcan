import {
  Button,
  CopyButton,
  Dialog,
  DialogContent,
  NewToken,
  SettingsAction,
  SettingsGroup,
  SettingsNote,
  SettingsRow,
  TokenList,
  type CapabilityDef,
  type CreatedToken,
  Switch,
} from "@popcan/ui"
import { Plus, Shield } from "lucide-react"
import { useMemo, useState } from "react"
import {
  tokensAutonomous,
  tokensCards,
  tokensCreate,
  tokensList,
  tokensRevoke,
  type AdminToken,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { Choice, Mono } from "./parts"
import { expiryDays, MCP_SCOPE, NEW_TOKEN_MODE, newTokenRequest, splitTokens } from "./model"
import { NewTokenMode, TokenModes } from "./tokens"
import type { BodyProps } from "./body"

function days(s: Settings, key: string) {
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

function tokenRows(list: readonly AdminToken[]) {
  return list.map((x) => ({
    id: x.id,
    name: x.name,
    capabilities: x.scopes,
    lastUsedAt: x.lastUsed ? x.lastUsed * 1000 : null,
    expiresAt: x.expires ? x.expires * 1000 : null,
  }))
}

export function Keys({ s, now }: BodyProps) {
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
  const [endpointCopied, setEndpointCopied] = useState(false)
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
        <SettingsRow label={t("agentp.mcp.endpoint")} description={t("agentp.mcp.endpointHint")}>
          <span className="flex min-w-0 items-center gap-1.5">
            <Mono>{`${window.location.origin}/mcp`}</Mono>
            <CopyButton
              {...kitProps.copyButton}
              copied={endpointCopied}
              copyLabel={t("common.action.copy")}
              onClick={() => copy(`${window.location.origin}/mcp`, () => setEndpointCopied(true))}
            />
          </span>
        </SettingsRow>
        <SettingsRow label={t("settings.access.origins.label")} description={t("settings.access.origins.description")}>
          <Mono>{s.get("server.origin") || window.location.origin}</Mono>
        </SettingsRow>
      </SettingsGroup>
      <SettingsNote icon={<Shield />}>{t("settings.panel.access.mcpNote")}</SettingsNote>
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
