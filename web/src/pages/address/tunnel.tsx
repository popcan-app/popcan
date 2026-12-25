import {
  Button,
  Callout,
  Dialog,
  DialogContent,
  Field,
  Input,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
} from "@popcan/ui"
import { ExternalLink } from "lucide-react"
import { useState } from "react"
import {
  tunnelConnect,
  tunnelDisconnect,
  tunnelGet,
  tunnelZones,
  type TunnelOverview,
  type TunnelZone,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import { Mono } from "../settings/parts"
import { namesOk, tidy, tunnelError, tunnelSummary } from "./tunnel-model"

const POLL = 5_000

function useWork() {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<MessageKey>()
  const work = (run: () => Promise<unknown>) =>
    void attempt(async () => {
      setBusy(true)
      setProblem(undefined)
      try {
        await run()
      } catch (e) {
        if (needsReauth(e)) throw e
        setProblem(tunnelError(e))
      } finally {
        setBusy(false)
      }
    })
  return { busy, problem: problem && t(problem), work }
}

function Typed({
  label,
  description,
  value,
  onChange,
  secret,
}: {
  label: string
  description?: string
  value: string
  onChange: (v: string) => void
  secret?: boolean
}) {
  return (
    <Field label={label} description={description}>
      <Input
        type={secret ? "password" : "text"}
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        translate="no"
        dir="ltr"
        maxLength={secret ? 512 : 63}
        value={value}
        onChange={(e) => onChange(e.currentTarget.value)}
      />
    </Field>
  )
}

export function TunnelRows({
  st,
  onConnect,
  onDisconnect,
}: {
  st: TunnelOverview
  onConnect: () => void
  onDisconnect: () => void
}) {
  const summary = tunnelSummary(st)
  if (!st.panel)
    return (
      <SettingsRow
        label={t("settings.network.tunnel.intro.label")}
        description={summary ? t(summary.key) : t("settings.network.tunnel.intro.description")}
      >
        <Button size="sm" disabled={st.state !== "off"} onClick={onConnect}>
          {t("settings.network.tunnel.start")}
        </Button>
      </SettingsRow>
    )
  return (
    <>
      <SettingsRow
        label={<Mono>{`https://${st.panel}`}</Mono>}
        description={
          summary ? (
            <span role="status" className={summary.bad ? "text-danger" : undefined}>
              {t(summary.key)}
            </span>
          ) : undefined
        }
      >
        <Button size="sm" disabled={st.state === "working"} onClick={onDisconnect}>
          {t("settings.network.tunnel.disconnect.open")}
        </Button>
      </SettingsRow>
      {st.pages ? (
        <SettingsRow
          label={t("settings.network.tunnel.pages.label")}
          description={<Mono>{`https://${st.pages}`}</Mono>}
        />
      ) : null}
    </>
  )
}

function Connect({ tokenUrl, close, done }: { tokenUrl: string; close: () => void; done: () => void }) {
  const { busy, problem, work } = useWork()
  const [token, setToken] = useState("")
  const [zones, setZones] = useState<TunnelZone[]>()
  const [zone, setZone] = useState("")
  const [panel, setPanel] = useState("popcan")
  const [pages, setPages] = useState("popcan-pages")
  const name = zones?.find((z) => z.id === zone)?.name
  const names = { panel: tidy(panel), pages: tidy(pages) }
  const cancel = <Button onClick={close}>{t("common.action.cancel")}</Button>
  if (!zones)
    return (
      <DialogContent
        {...kitProps.dialogContent}
        title={t("settings.network.tunnel.token.title")}
        description={t("settings.network.tunnel.token.description")}
        footer={
          <>
            {cancel}
            <Button
              variant="primary"
              disabled={busy || !token.trim()}
              onClick={() =>
                work(async () => {
                  const found = await tunnelZones({ token: token.trim() })
                  setZones(found)
                  setZone(found[0]?.id ?? "")
                })
              }
            >
              {t("settings.network.tunnel.token.next")}
            </Button>
          </>
        }
      >
        <Callout tone="warn" title={t("settings.network.tunnel.warning")} />
        <p className="text-sm">{t("settings.network.tunnel.token.rights")}</p>
        <Button onClick={() => window.open(tokenUrl, "_blank", "noopener,noreferrer")}>
          <ExternalLink aria-hidden />
          {t("settings.network.tunnel.token.open")}
        </Button>
        <Typed
          secret
          label={t("settings.network.tunnel.token.label")}
          description={t("settings.network.tunnel.token.hint")}
          value={token}
          onChange={setToken}
        />
        <ErrorLine text={problem} />
      </DialogContent>
    )
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("settings.network.tunnel.zone.title")}
      description={t("settings.network.tunnel.zone.description")}
      footer={
        <>
          {cancel}
          <Button
            variant="primary"
            disabled={busy || !name || !namesOk(names.panel, names.pages)}
            onClick={() =>
              work(async () => {
                await tunnelConnect({ token: token.trim(), zone, ...names })
                done()
              })
            }
          >
            {t("settings.network.tunnel.zone.submit")}
          </Button>
        </>
      }
    >
      {name ? (
        <>
          <Field label={t("settings.network.tunnel.zone.label")}>
            <SettingsSelect
              label={t("settings.network.tunnel.zone.label")}
              value={zone}
              onValueChange={setZone}
              options={zones.map((z) => ({ value: z.id, label: z.name }))}
            />
          </Field>
          <Typed label={t("settings.network.tunnel.zone.panel")} value={panel} onChange={setPanel} />
          <Typed
            label={t("settings.network.tunnel.zone.pages")}
            description={t("settings.network.tunnel.zone.pagesHint")}
            value={pages}
            onChange={setPages}
          />
          <p className="text-sm [overflow-wrap:anywhere]">
            {namesOk(names.panel, names.pages)
              ? t(names.pages ? "settings.network.tunnel.zone.resultPages" : "settings.network.tunnel.zone.result", {
                  panel: `${names.panel}.${name}`,
                  pages: `${names.pages}.${name}`,
                })
              : t("settings.network.tunnel.error.names")}
          </p>
        </>
      ) : (
        <p className="text-sm">{t("settings.network.tunnel.zone.empty")}</p>
      )}
      <ErrorLine text={problem} />
    </DialogContent>
  )
}

function Disconnect({ st, close, done }: { st: TunnelOverview; close: () => void; done: () => void }) {
  const { busy, problem, work } = useWork()
  const [token, setToken] = useState("")
  const run = (leave: boolean) =>
    work(async () => {
      await tunnelDisconnect(leave ? { leave } : { token: token.trim() })
      done()
    })
  const again = problem !== undefined || st.state === "unfinished"
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("settings.network.tunnel.disconnect.title")}
      description={t("settings.network.tunnel.disconnect.description", { panel: st.panel ?? "" })}
      footer={
        <>
          <Button onClick={close}>{t("common.action.cancel")}</Button>
          {again ? (
            <Button disabled={busy} onClick={() => run(true)}>
              {t("settings.network.tunnel.disconnect.leave")}
            </Button>
          ) : null}
          <Button variant="danger" disabled={busy} onClick={() => run(false)}>
            {t("settings.network.tunnel.disconnect.submit")}
          </Button>
        </>
      }
    >
      <p className="text-sm">{t("settings.network.tunnel.disconnect.after")}</p>
      {again ? (
        <>
          <Typed
            secret
            label={t("settings.network.tunnel.disconnect.token")}
            description={t("settings.network.tunnel.disconnect.tokenHint")}
            value={token}
            onChange={setToken}
          />
          <p className="text-sm">{t("settings.network.tunnel.disconnect.leaveHint")}</p>
        </>
      ) : null}
      <ErrorLine text={problem} />
    </DialogContent>
  )
}

export function Tunnel({ s }: { s: Settings }) {
  const q = useQuery("tunnel", () => tunnelGet(), POLL)
  const [open, setOpen] = useState<"connect" | "disconnect">()
  const st = q.data
  if (!st) return null
  const close = () => {
    setOpen(undefined)
    q.reload()
  }
  const done = () => {
    close()
    s.reload()
  }
  return (
    <SettingsGroup title={t("settings.network.tunnel.title")}>
      <TunnelRows st={st} onConnect={() => setOpen("connect")} onDisconnect={() => setOpen("disconnect")} />
      <Dialog open={open !== undefined} onOpenChange={(o) => (o ? undefined : close())}>
        {open === "connect" ? <Connect tokenUrl={st.tokenUrl} close={close} done={done} /> : null}
        {open === "disconnect" ? <Disconnect st={st} close={close} done={done} /> : null}
      </Dialog>
    </SettingsGroup>
  )
}
