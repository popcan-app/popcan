import {
  Button,
  Callout,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  Field,
  Input,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Switch,
  Textarea,
  VpnConnectionCard,
  VpnImportOptions,
} from "@popcan/ui"
import { Code, FileText, Gauge, Plug, QrCode, TriangleAlert, User } from "lucide-react"
import { useState } from "react"
import {
  netApplyStatus,
  netExitConfig,
  netExitImport,
  netExitProbe,
  netExitRemove,
  netExitUpdate,
  type ApplyStatus,
  type Device,
  type ExitView,
  type Safety,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import {
  ago,
  applyErrorText,
  cardStatus,
  kindLabel,
  reconnectLabel,
  reconnectOptions,
  reconnectValue,
  routeLabels,
  statusText,
  warningText,
  type RouteNames,
} from "./exits-model"
import { errText, ErrorNote, UdpNote } from "./parts"

const MAX_CONFIG = 16 * 1024

const gaugeIcon = <Gauge aria-hidden />
const codeIcon = <Code aria-hidden />
const warnIcon = <TriangleAlert />

type ImportKind = "conf" | "qr"

interface Detector {
  detect: (image: ImageBitmap) => Promise<{ rawValue: string }[]>
}
type DetectorCtor = new (options: { formats: string[] }) => Detector

function barcodeDetector(): DetectorCtor | undefined {
  return (globalThis as { BarcodeDetector?: DetectorCtor }).BarcodeDetector
}

async function decodeQr(file: File): Promise<string> {
  const Ctor = barcodeDetector()
  if (!Ctor) throw new Error(t("internetp.vpn.import.qrUnsupported"))
  const bitmap = await createImageBitmap(file)
  try {
    const codes = await new Ctor({ formats: ["qr_code"] }).detect(bitmap)
    const text = codes[0]?.rawValue ?? ""
    if (!text) throw new Error(t("internetp.vpn.import.qrNone"))
    return text.slice(0, MAX_CONFIG)
  } finally {
    bitmap.close()
  }
}

function ImportDialog({ kind, onClose, onDone }: { kind: ImportKind; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState("")
  const [config, setConfig] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const load = (file: File | undefined) => {
    if (!file) return
    setError(undefined)
    if (kind === "conf") {
      if (file.size > MAX_CONFIG) {
        setError(t("internetp.vpn.import.tooBig"))
        return
      }
      void file.text().then((s) => {
        setConfig(s)
        if (!name) setName(file.name.replace(/\.conf$/i, "").slice(0, 64))
      })
      return
    }
    decodeQr(file)
      .then(setConfig)
      .catch((e: unknown) => setError(errText(e)))
  }
  const submit = () => {
    setBusy(true)
    setError(undefined)
    netExitImport({ name: name.trim(), config })
      .then(() => {
        onDone()
        onClose()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={kind === "conf" ? t("internet.vpn.add.wireguard.title") : t("internet.vpn.add.qr.title")}
        description={
          kind === "conf" ? t("internet.vpn.add.wireguard.description") : t("internet.vpn.add.qr.description")
        }
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Field label={t("internetp.vpn.import.name")}>
            <Input value={name} maxLength={64} dir="auto" onChange={(e) => setName(e.currentTarget.value)} />
          </Field>
          <Field label={kind === "conf" ? t("internetp.vpn.import.file") : t("internetp.vpn.import.image")}>
            <Input
              type="file"
              accept={kind === "conf" ? ".conf,text/plain" : "image/*"}
              onChange={(e) => load(e.currentTarget.files?.[0])}
            />
          </Field>
          <Field label={t("internetp.vpn.import.config")} error={error}>
            <Textarea
              value={config}
              rows={8}
              dir="ltr"
              spellCheck={false}
              autoComplete="off"
              className="font-mono"
              maxLength={MAX_CONFIG}
              onChange={(e) => setConfig(e.currentTarget.value)}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" loading={busy} disabled={!name.trim() || !config.trim()}>
              {t("common.action.add")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function EditDialog({ exit, onClose, onDone }: { exit: ExitView; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState(exit.name)
  const [config, setConfig] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const submit = () => {
    setBusy(true)
    setError(undefined)
    const body: { name?: string; config?: string } = {}
    if (name.trim() !== exit.name) body.name = name.trim()
    if (config.trim()) body.config = config
    netExitUpdate({ id: exit.id }, body)
      .then(() => {
        onDone()
        onClose()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("internetp.vpn.edit.title", { name: exit.name })}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Field label={t("internetp.vpn.import.name")}>
            <Input value={name} maxLength={64} dir="auto" onChange={(e) => setName(e.currentTarget.value)} />
          </Field>
          <Field label={t("internetp.vpn.edit.config")} description={t("internetp.vpn.edit.configHint")} error={error}>
            <Textarea
              value={config}
              rows={6}
              dir="ltr"
              spellCheck={false}
              autoComplete="off"
              className="font-mono"
              maxLength={MAX_CONFIG}
              onChange={(e) => setConfig(e.currentTarget.value)}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" loading={busy} disabled={!name.trim()}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ConfigDialog({ exit, onClose }: { exit: ExitView; onClose: () => void }) {
  const config = useQuery(`net:exit-config:${exit.id}`, () => netExitConfig({ id: exit.id }))
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("internet.vpn.menu.showConfig")}
        description={t("internetp.vpn.config.description")}
      >
        <ErrorNote text={config.error ? errText(config.error) : undefined} />
        <pre
          dir="ltr"
          className="max-h-80 min-w-0 overflow-auto rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]"
        >
          {config.data?.config ?? ""}
        </pre>
      </DialogContent>
    </Dialog>
  )
}

function RemoveDialog({ exit, onClose, onDone }: { exit: ExitView; onClose: () => void; onDone: () => void }) {
  const [error, setError] = useState<string>()
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("internetp.vpn.remove.title", { name: exit.name })}
        description={t("internetp.vpn.remove.description")}
      >
        <ErrorNote text={error} />
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          <Button
            variant="danger"
            onClick={() => {
              netExitRemove({ id: exit.id })
                .then(() => {
                  onDone()
                  onClose()
                })
                .catch((e: unknown) => setError(errText(e)))
            }}
          >
            {t("common.action.remove")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function DeviceStatus({ devices }: { devices: readonly Device[] }) {
  const ids = devices.map((d) => d.id).join(",")
  const status = useQuery(
    `net:apply:${ids}`,
    () =>
      Promise.all(
        devices.map((d) =>
          netApplyStatus({ device: d.id }).then(
            (s): [Device, ApplyStatus | undefined] => [d, s],
            (): [Device, ApplyStatus | undefined] => [d, undefined],
          ),
        ),
      ),
    30_000,
  )
  const rows = (status.data ?? []).filter(([, s]) => s && (s.error || s.warnings.length > 0))
  if (rows.length === 0) return null
  return (
    <section className="grid min-w-0 gap-2">
      {rows.map(([d, s]) => (
        <Callout key={d.id} tone={s?.error ? "danger" : "warn"} icon={warnIcon} title={<bdi>{d.name}</bdi>}>
          <ul className="grid gap-0.5">
            {s?.error ? <li>{applyErrorText(s.error)}</li> : null}
            {(s?.warnings ?? []).map((w) => (
              <li key={w}>{warningText(w)}</li>
            ))}
          </ul>
        </Callout>
      ))}
    </section>
  )
}

export interface VpnViewProps {
  exits: readonly ExitView[]
  safety: Safety | undefined
  devices: readonly Device[]
  names: RouteNames
  onExitsChanged: () => void
  onSafety: (next: Safety) => void
}

export function VpnView({ exits, safety, devices, names, onExitsChanged, onSafety }: VpnViewProps) {
  const now = useNow(5_000)
  const [importing, setImporting] = useState<ImportKind>()
  const [editing, setEditing] = useState<ExitView>()
  const [removing, setRemoving] = useState<ExitView>()
  const [showing, setShowing] = useState<ExitView>()
  const [probed, setProbed] = useState<Record<string, number>>({})
  const [busy, setBusy] = useState<Record<string, boolean>>({})
  const [error, setError] = useState<string>()
  const toggle = (e: ExitView, enabled: boolean) => {
    setError(undefined)
    setBusy((b) => ({ ...b, [e.id]: true }))
    netExitUpdate({ id: e.id }, { enabled })
      .then(onExitsChanged)
      .catch((err: unknown) => setError(errText(err)))
      .finally(() => setBusy((b) => ({ ...b, [e.id]: false })))
  }
  const probe = (e: ExitView) => {
    setError(undefined)
    netExitProbe({ id: e.id })
      .then((r) => setProbed((p) => ({ ...p, [e.id]: r.latencyMs })))
      .catch((err: unknown) => setError(errText(err)))
  }
  const steered = exits.some((e) => e.routes.length > 0)
  const options = [
    {
      id: "conf",
      icon: <FileText />,
      title: t("internet.vpn.add.wireguard.title"),
      description: t("internet.vpn.add.wireguard.description"),
    },
    {
      id: "qr",
      icon: <QrCode />,
      title: t("internet.vpn.add.qr.title"),
      description: barcodeDetector() ? t("internet.vpn.add.qr.description") : t("internetp.vpn.import.qrUnsupported"),
    },
    {
      id: "ovpn",
      icon: <FileText />,
      title: t("internet.vpn.add.openvpn.title"),
      description: t("internetp.vpn.add.soon"),
      disabled: true,
    },
    {
      id: "service",
      icon: <User />,
      title: t("internet.vpn.add.service.title"),
      description: t("internetp.vpn.add.soon"),
      disabled: true,
    },
    {
      id: "tailscale",
      icon: <Plug />,
      title: t("internet.vpn.add.tailscale.title"),
      description: t("internetp.vpn.add.soon"),
      disabled: true,
    },
  ]
  const reconnect = safety?.reconnect ?? 10
  const reconnectList = reconnectOptions(reconnect)
  return (
    <>
      <DeviceStatus devices={devices} />
      <ErrorNote text={error} />
      {exits.length === 0 ? (
        <Empty title={t("internetp.vpn.empty.title")} description={t("internetp.vpn.empty.description")} />
      ) : (
        <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(18rem,1fr))] gap-3">
          {exits.map((e) => {
            const status = cardStatus(e)
            return (
              <VpnConnectionCard
                {...kitProps.vpnConnectionCard}
                key={e.id}
                name={e.name}
                kind={kindLabel(e.kind)}
                endpoint={e.endpoint}
                status={status}
                statusText={statusText(e, probed[e.id])}
                handshake={status === "offline" ? undefined : ago(e.handshakeAt, now)}
                received={e.rx > 0 ? bytes(e.rx) : undefined}
                sent={e.tx > 0 ? bytes(e.tx) : undefined}
                routes={routeLabels(e.routes, names)}
                disabled={busy[e.id] === true}
                onConnect={() => toggle(e, true)}
                onDisconnect={() => toggle(e, false)}
                onEdit={() => setEditing(e)}
                onRemove={() => setRemoving(e)}
                menuItems={
                  <>
                    <DropdownMenuItem onSelect={() => probe(e)} disabled={status !== "online"}>
                      {gaugeIcon}
                      {t("internet.vpn.menu.speedTest")}
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => setShowing(e)}>
                      {codeIcon}
                      {t("internet.vpn.menu.showConfig")}
                    </DropdownMenuItem>
                  </>
                }
              />
            )
          })}
        </div>
      )}
      <VpnImportOptions
        title={t("internet.vpn.add.title")}
        options={options}
        onImport={(id) => {
          if (id === "conf" || (id === "qr" && barcodeDetector())) setImporting(id)
        }}
      />
      {steered ? <UdpNote /> : null}
      <SettingsGroup title={t("internet.vpn.safety.title")}>
        <SettingsRow
          label={t("internet.vpn.safety.killSwitch.label")}
          description={t("internet.vpn.safety.killSwitch.description")}
        >
          <Switch
            aria-label={t("internet.vpn.safety.killSwitch.label")}
            checked={safety?.killSwitch ?? true}
            disabled={!safety}
            onCheckedChange={(killSwitch) => safety && onSafety({ ...safety, killSwitch })}
          />
        </SettingsRow>
        <SettingsRow label={t("internet.vpn.safety.dns.label")} description={t("internet.vpn.safety.dns.description")}>
          <Switch
            aria-label={t("internet.vpn.safety.dns.label")}
            checked={safety?.vpnDns ?? true}
            disabled={!safety}
            onCheckedChange={(vpnDns) => safety && onSafety({ ...safety, vpnDns })}
          />
        </SettingsRow>
        <SettingsRow label={t("internet.vpn.safety.reconnect.label")}>
          <SettingsSelect
            label={t("internet.vpn.safety.reconnect.label")}
            value={reconnectLabel(reconnect)}
            options={reconnectList.map(reconnectLabel)}
            disabled={!safety}
            onValueChange={(v) => {
              const s = reconnectValue(v, reconnectList)
              if (safety && s !== undefined) onSafety({ ...safety, reconnect: s })
            }}
          />
        </SettingsRow>
      </SettingsGroup>
      {importing ? (
        <ImportDialog kind={importing} onClose={() => setImporting(undefined)} onDone={onExitsChanged} />
      ) : null}
      {editing ? <EditDialog exit={editing} onClose={() => setEditing(undefined)} onDone={onExitsChanged} /> : null}
      {removing ? (
        <RemoveDialog exit={removing} onClose={() => setRemoving(undefined)} onDone={onExitsChanged} />
      ) : null}
      {showing ? <ConfigDialog exit={showing} onClose={() => setShowing(undefined)} /> : null}
    </>
  )
}
