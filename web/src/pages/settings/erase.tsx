import { Button, Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import { backupsOwnStatus, machinesList, tunnelGet } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { erasePopcan } from "../../lib/erased"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { listed, machinesOn } from "../machines/model"
import { SERVERS } from "../machines/paths"
import { ENABLED } from "../server-apps/switch"
import { settingsPath } from "./map"
import { Act, Dlg, DlgActions, Group, Row } from "./quiet"
import { saidWhen } from "./said"

const WORD = "erase"

const GOES = ["account", "stash", "personal", "agents", "apps", "settings"] as const
const STAYS = ["phone", "backups", "downloads", "elsewhere"] as const

const Items = ({ title, items }: { title: string; items: readonly string[] }) => (
  <section className="grid min-w-0 content-start gap-2">
    <h3 className="text-sm font-medium">{title}</h3>
    <ul className="grid gap-1.5 text-sm text-muted-foreground">
      {items.map((text) => (
        <li key={text}>{text}</li>
      ))}
    </ul>
  </section>
)

function EraseDialog({ now, onClose }: { now: number; onClose: () => void }) {
  const form = useId()
  const [word, setWord] = useState("")
  const [busy, setBusy] = useState(false)
  const tunnel = useQuery("tunnel", () => tunnelGet())
  const last = useQuery("backups-own-status", () => backupsOwnStatus()).data?.last
  const settings = useSettings()
  const several = machinesOn(settings)
  const goes = GOES.filter((x) => x !== "apps" || settings.get(ENABLED) === "true")
  const list = useQuery(`machines:${several}`, () => (several ? machinesList() : Promise.resolve([])))
  const panel = tunnel.data?.panel
  const servers = (list.data ?? []).filter((m) => !m.main)
  const title = t("settings.erase.title")
  if (panel || servers.length > 0)
    return (
      <Dlg
        onClose={onClose}
        title={title}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button variant="neutral" onClick={() => navigate(panel ? settingsPath("address") : SERVERS)}>
              {t(panel ? "settings.erase.openAddress" : "settings.erase.openServers")}
            </Button>
          </>
        }
      >
        <p role="status" className="text-sm">
          {panel
            ? t("settings.erase.tunnel", { panel })
            : t("settings.erase.servers", { names: listed(servers.map((m) => m.name)), count: servers.length })}
        </p>
      </Dlg>
    )
  const ready = word.trim().toLowerCase() === WORD && !tunnel.loading && !list.loading
  return (
    <Dlg
      onClose={onClose}
      title={title}
      description={t("settings.erase.description")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("settings.danger.reset.label")}
          danger
          busy={busy}
          disabled={!ready}
        />
      }
    >
      <div className="grid min-w-0 grid-cols-2 gap-x-6 gap-y-4 max-md:grid-cols-1">
        <Items title={t("settings.erase.goes.title")} items={goes.map((x) => t(`settings.erase.goes.${x}`))} />
        <Items title={t("settings.erase.stays.title")} items={STAYS.map((x) => t(`settings.erase.stays.${x}`))} />
      </div>
      <p className="text-sm text-muted-foreground">{t("settings.erase.giveAway")}</p>
      <p className="text-sm">
        {last && last.status === "done"
          ? t("settings.erase.backup", { when: saidWhen(last.finished ?? last.created, now) })
          : t("settings.erase.noBackup")}
      </p>
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready || busy) return
          setBusy(true)
          void attempt(erasePopcan).finally(() => setBusy(false))
        }}
      >
        <Field label={t("settings.erase.type", { word: WORD })}>
          <Input value={word} autoComplete="off" autoCapitalize="none" onChange={(e) => setWord(e.target.value)} />
        </Field>
      </form>
    </Dlg>
  )
}

export function Erase({ now }: { now: number }) {
  const [open, setOpen] = useState(false)
  return (
    <Group title={t("settings.danger.zone.title")}>
      <Row label={t("settings.danger.reset.label")} hint={t("settings.panel.danger.reset.description")}>
        <Act variant="danger-ghost" className="text-danger" onClick={() => setOpen(true)}>
          {t("settings.danger.reset.button")}
        </Act>
      </Row>
      {open && <EraseDialog now={now} onClose={() => setOpen(false)} />}
    </Group>
  )
}
