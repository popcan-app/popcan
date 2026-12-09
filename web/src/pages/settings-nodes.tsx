import {
  Button,
  CopyField,
  Dialog,
  DialogContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Field,
  Input,
  SettingsGroup,
  SettingsRow,
  Switch,
  Tag,
  Textarea,
} from "@popcan/ui"
import { Globe, HardDrive, Link2, Plus, Trash2 } from "lucide-react"
import { useState } from "react"
import {
  joinAttempt,
  joinDecide,
  joinPending,
  joinStart,
  joinTokenCreate,
  joinTokenRevoke,
  serversDevices,
  serversList,
  serversRemove,
  serversRotateKey,
  type Emoji,
  type Pending,
  type Self,
  type Token,
} from "../api/api.gen"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { dateTime } from "../lib/format"
import type { Settings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { needsReauth } from "../shell/reauth"
import { failureKey, isMember, relayKey, startProblemKey, unreachableServers } from "./nodes-model"
import { Mono, Muted, type Guarded } from "./settings-parts"

function Codes({ emoji, fingerprint }: { emoji: readonly Emoji[]; fingerprint: string }) {
  const items = emoji.map((e, i) => ({ ...e, key: `${i}:${e.name}` }))
  return (
    <div className="grid min-w-0 gap-1">
      <ul className="flex min-w-0 flex-wrap gap-3">
        {items.map((e) => (
          <li key={e.key} className="grid justify-items-center gap-0.5">
            <span aria-hidden className="text-2xl">
              {e.char}
            </span>
            <span className="text-xs text-muted-foreground">{e.name}</span>
          </li>
        ))}
      </ul>
      <Mono>{t("nodes.code", { code: fingerprint })}</Mono>
    </div>
  )
}

function Waiting({ guarded, onDone }: { guarded: Guarded; onDone: () => void }) {
  const pending = useQuery("settings-join-pending", () => joinPending(), 3_000)
  const [failed, setFailed] = useState(false)
  const list = pending.data ?? []
  const decide = (p: Pending, accept: boolean) =>
    void guarded(async () => {
      setFailed(false)
      try {
        await joinDecide({ id: p.id }, { accept, fingerprint: p.fingerprint })
      } catch (e) {
        if (needsReauth(e)) throw e
        setFailed(true)
      }
      pending.reload()
      onDone()
    })
  if (list.length === 0 && !failed) return null
  return (
    <SettingsGroup title={t("nodes.pending.title")}>
      {list.map((p) => (
        <SettingsRow
          key={p.id}
          icon={<HardDrive />}
          label={<bdi className="truncate">{p.name}</bdi>}
          description={
            <div className="grid min-w-0 gap-2">
              <Codes emoji={p.emoji} fingerprint={p.fingerprint} />
              <span>{t("nodes.approve.question")}</span>
            </div>
          }
        >
          <Button size="sm" variant="primary" onClick={() => decide(p, true)}>
            {t("nodes.approve.action")}
          </Button>
          <Button size="sm" onClick={() => decide(p, false)}>
            {t("nodes.decline")}
          </Button>
        </SettingsRow>
      ))}
      {failed ? <SettingsRow label={<span role="alert">{t("nodes.pending.error")}</span>} /> : null}
    </SettingsGroup>
  )
}

function Ways({
  s,
  guarded,
  relay,
  onDone,
}: {
  s: Settings
  guarded: Guarded
  relay: Self["relay"] | undefined
  onDone: () => void
}) {
  const [token, setToken] = useState<Token>()
  const [joining, setJoining] = useState(false)
  const linkOn = s.get("link.enabled") === "true"
  const ddns = s.get("link.ddns") === "true"
  return (
    <>
      <SettingsGroup title={t("nodes.ways.title")}>
        <SettingsRow
          icon={<Globe />}
          label={t("nodes.relay.label")}
          description={<span role="status">{t(relayKey(linkOn, ddns, relay))}</span>}
        >
          <Switch
            aria-label={t("nodes.relay.label")}
            checked={linkOn && (ddns || s.get("link.relay") === "true")}
            disabled={!s.ready || !linkOn || ddns}
            onCheckedChange={(on) => void guarded(() => s.put("link.relay", String(on)).then(onDone))}
          />
        </SettingsRow>
        <SettingsRow icon={<Plus />} label={t("nodes.invite.label")} description={t("nodes.invite.description")}>
          <Button size="sm" onClick={() => void guarded(() => joinTokenCreate().then(setToken))}>
            {t("nodes.invite.open")}
          </Button>
        </SettingsRow>
        <SettingsRow icon={<Link2 />} label={t("nodes.join.label")} description={t("nodes.join.description")}>
          <Button size="sm" onClick={() => setJoining(true)}>
            {t("nodes.join.open")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <Dialog open={token !== undefined} onOpenChange={(o) => !o && setToken(undefined)}>
        {token ? <TokenDialog token={token} guarded={guarded} close={() => setToken(undefined)} /> : null}
      </Dialog>
      <Dialog
        open={joining}
        onOpenChange={(o) => {
          setJoining(o)
          if (!o) onDone()
        }}
      >
        {joining ? <JoinDialog guarded={guarded} /> : null}
      </Dialog>
    </>
  )
}

function TokenDialog({ token, guarded, close }: { token: Token; guarded: Guarded; close: () => void }) {
  const [copied, setCopied] = useState(false)
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("nodes.invite.title")}
      description={t("nodes.invite.help")}
      footer={
        <Button onClick={() => void guarded(() => joinTokenRevoke({ id: token.id }).finally(close))}>
          {t("nodes.cancel.token")}
        </Button>
      }
    >
      <CopyField
        {...kitProps.copyField}
        label={t("nodes.invite.title")}
        value={token.text}
        copied={copied}
        onCopy={(v) => void navigator.clipboard.writeText(v).then(() => setCopied(true))}
      />
      <Muted>{t("nodes.invite.expires", { time: dateTime(Date.parse(token.expires) / 1000) })}</Muted>
      {token.relay ? null : (
        <Muted>{t(token.addresses > 0 ? "nodes.invite.direct" : "nodes.invite.addressless")}</Muted>
      )}
    </DialogContent>
  )
}

function KeyDialog({ self }: { self: Self }) {
  const [copied, setCopied] = useState<string>()
  const field = (label: string, value: string) => (
    <CopyField
      {...kitProps.copyField}
      label={label}
      value={value}
      copied={copied === value}
      onCopy={(v) => void navigator.clipboard.writeText(v).then(() => setCopied(v))}
    />
  )
  return (
    <DialogContent {...kitProps.dialogContent} title={t("nodes.key.title")} description={t("nodes.key.intro")}>
      {field(t("nodes.key.id"), self.id)}
      {field(t("nodes.key.raw"), self.publicKey)}
    </DialogContent>
  )
}

function JoinDialog({ guarded }: { guarded: Guarded }) {
  const [token, setToken] = useState("")
  const [address, setAddress] = useState("")
  const [attempt, setAttempt] = useState<string>()
  const [problem, setProblem] = useState<MessageKey>()
  const q = useQuery(
    `join-attempt:${attempt ?? ""}`,
    () => (attempt ? joinAttempt({ id: attempt }) : Promise.resolve(undefined)),
    attempt ? 1_500 : 0,
  )
  const a = q.data
  const failed = problem ?? (a?.state === "failed" ? failureKey(a.reason) : q.error ? failureKey(undefined) : undefined)
  const waiting = attempt !== undefined && !failed
  const start = () =>
    void guarded(async () => {
      setProblem(undefined)
      setAttempt(undefined)
      try {
        const next = await joinStart({ token: token.trim(), address: address.trim() || undefined })
        setAttempt(next.id)
      } catch (e) {
        if (needsReauth(e)) throw e
        setProblem(startProblemKey(e))
      }
    })
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("nodes.join.title")}
      description={t("nodes.join.description")}
      footer={
        waiting ? undefined : (
          <Button variant="primary" disabled={!token.trim()} onClick={start}>
            {t("nodes.join.start")}
          </Button>
        )
      }
    >
      {waiting ? (
        <div role="status" className="grid min-w-0 gap-3 text-sm">
          {a?.state === "compare" ? (
            <>
              <Codes emoji={a.emoji ?? []} fingerprint={a.fingerprint ?? ""} />
              <p>{t("nodes.join.compare")}</p>
            </>
          ) : a?.state === "joined" ? (
            <p>{t("nodes.join.joined", { name: a.mainName ?? "" })}</p>
          ) : (
            <p>{t("nodes.join.connecting")}</p>
          )}
        </div>
      ) : (
        <>
          <Field label={t("nodes.join.token")}>
            <Textarea
              rows={4}
              dir="ltr"
              translate="no"
              autoComplete="off"
              spellCheck={false}
              maxLength={512}
              value={token}
              onChange={(e) => setToken(e.currentTarget.value)}
            />
          </Field>
          <Field label={t("nodes.join.address")} description={t("nodes.join.addressHelp")}>
            <Input
              dir="ltr"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              maxLength={262}
              value={address}
              onChange={(e) => setAddress(e.currentTarget.value)}
            />
          </Field>
        </>
      )}
      {failed ? (
        <p role="alert" className="text-sm text-danger">
          {t(failed)}
        </p>
      ) : null}
    </DialogContent>
  )
}

function Rotate({ self, guarded, onDone }: { self: Self | undefined; guarded: Guarded; onDone: () => void }) {
  const [asking, setAsking] = useState(false)
  const [down, setDown] = useState(0)
  const [missed, setMissed] = useState(0)
  const rotate = (force: boolean) =>
    guarded(async () => {
      try {
        const r = await serversRotateKey({ force })
        setAsking(false)
        setDown(0)
        setMissed(r.unreached.length)
        onDone()
      } catch (e) {
        const n = unreachableServers(e)
        if (n === 0) throw e
        setDown(n)
      }
    })
  const since = self ? Date.parse(self.keySince) / 1000 : 0
  return (
    <>
      <SettingsRow
        label={t("settings.nodes.rotate.label")}
        description={
          self?.rotating
            ? t("nodes.rotate.waiting")
            : since > 0
              ? t("nodes.rotate.since", { time: dateTime(since) })
              : undefined
        }
      >
        <Button size="sm" disabled={!self} onClick={() => setAsking(true)}>
          {t("settings.nodes.rotate.button")}
        </Button>
      </SettingsRow>
      {missed > 0 ? (
        <SettingsRow label={<span className="text-danger">{t("nodes.rotate.missed", { count: missed })}</span>} />
      ) : null}
      <Dialog
        open={asking}
        onOpenChange={(o) => {
          setAsking(o)
          if (!o) setDown(0)
        }}
      >
        <DialogContent {...kitProps.dialogContent} title={t("settings.nodes.rotate.label")}>
          <p className="text-sm text-muted-foreground">{t("nodes.rotate.question")}</p>
          {down > 0 ? (
            <p role="alert" className="text-sm text-danger">
              {t("nodes.rotate.unreachable", { count: down })}
            </p>
          ) : null}
          <div className="flex justify-end gap-2">
            <Button onClick={() => setAsking(false)}>{t("common.action.cancel")}</Button>
            <Button variant={down > 0 ? "danger" : "primary"} onClick={() => void rotate(down > 0)}>
              {down > 0 ? t("nodes.rotate.anyway") : t("settings.nodes.rotate.button")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

export function Nodes({ s, guarded }: { s: Settings; guarded: Guarded }) {
  const servers = useQuery("settings-servers", () => serversList(), 5_000)
  const remote = useQuery("settings-servers-devices", () => serversDevices(), 10_000)
  const [removing, setRemoving] = useState<{ id: string; name: string } | null>(null)
  const [showKey, setShowKey] = useState(false)
  const list = servers.data?.servers ?? []
  const states = new Map((remote.data ?? []).map((r) => [r.id, r.state]))
  return (
    <>
      <SettingsGroup title={t("settings.nodes.connected.title")}>
        <SettingsRow
          icon={<HardDrive />}
          iconTone="primary"
          label={t("settings.panel.nodes.thisServer")}
          description={<Mono>{servers.data?.id ?? ""}</Mono>}
        >
          <Tag size="sm">{t(isMember(list) ? "settings.nodes.node" : "settings.nodes.primary")}</Tag>
        </SettingsRow>
        {list.map((sv) => {
          const state = states.get(sv.id)
          const stateKey = state ? (`nodes.state.${state}` as const) : undefined
          return (
            <SettingsRow
              key={sv.id}
              icon={<HardDrive />}
              iconTone="primary"
              label={<bdi className="truncate">{sv.name}</bdi>}
              description={
                <span className="inline-flex min-w-0 flex-wrap items-center gap-1">
                  <Tag size="sm">{sv.role === "main" ? t("settings.nodes.primary") : t("settings.nodes.node")}</Tag>
                  <Mono>{sv.short}</Mono>
                  {stateKey ? <Muted>{t(stateKey)}</Muted> : null}
                </span>
              }
            >
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button size="sm" variant="flat" aria-label={t("settings.nodes.manageAria", { name: sv.name })}>
                    {t("common.action.manage")}
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem tone="danger" onSelect={() => setRemoving({ id: sv.id, name: sv.name })}>
                    <Trash2 aria-hidden />
                    {t("common.action.remove")}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </SettingsRow>
          )
        })}
        {servers.data && list.length === 0 ? <SettingsRow label={t("settings.panel.nodes.none")} /> : null}
      </SettingsGroup>
      <Waiting guarded={guarded} onDone={servers.reload} />
      <Ways s={s} guarded={guarded} relay={servers.data?.relay} onDone={servers.reload} />
      <SettingsGroup title={t("settings.nodes.trust.title")}>
        <SettingsRow label={t("settings.nodes.signing.label")} description={t("settings.nodes.signing.description")}>
          <Tag tone="ok">{t("settings.nodes.signing.on")}</Tag>
        </SettingsRow>
        <SettingsRow
          label={t("nodes.key.label")}
          description={servers.data ? <Mono>{servers.data.short}</Mono> : t("nodes.key.description")}
        >
          <Button size="sm" disabled={!servers.data} onClick={() => setShowKey(true)}>
            {t("nodes.key.show")}
          </Button>
        </SettingsRow>
        <Rotate self={servers.data} guarded={guarded} onDone={servers.reload} />
      </SettingsGroup>
      <Dialog open={showKey && servers.data !== undefined} onOpenChange={setShowKey}>
        {servers.data ? <KeyDialog self={servers.data} /> : null}
      </Dialog>
      <Dialog open={removing !== null} onOpenChange={(o) => !o && setRemoving(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("common.action.remove")}>
          <p className="text-sm text-muted-foreground">
            {t("settings.panel.nodes.removeQuestion", { name: removing?.name ?? "" })}
          </p>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setRemoving(null)}>{t("common.action.cancel")}</Button>
            <Button
              variant="danger"
              onClick={() => {
                const r = removing
                setRemoving(null)
                if (r) void guarded(() => serversRemove({ id: r.id }).then(servers.reload))
              }}
            >
              {t("common.action.remove")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}
