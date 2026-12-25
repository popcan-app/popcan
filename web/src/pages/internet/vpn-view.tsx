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
  Skeleton,
  Switch,
  Textarea,
  VpnConnectionCard,
  VpnImportOptions,
} from "@popcan/ui"
import { Code, FileText, Gauge, Plug, QrCode, Timer, TriangleAlert, User } from "lucide-react"
import { useState } from "react"
import {
  netApplyStatus,
  netExitConfig,
  netExitImport,
  netExitImportOpenvpn,
  netExitProbe,
  netExitRemove,
  netExitUpdate,
  type Device,
  type ExitView,
  type NetExitUpdateRequest,
  type SafetyView,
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
  exitPlace,
  isMachine,
  fitName,
  kindLabel,
  MAX_CONFIG,
  nameTooLong,
  readConfig,
  reconnectLabel,
  reconnectOptions,
  reconnectValue,
  routeLabels,
  statusText,
  warningText,
  type RouteNames,
} from "./exits-model"
import { errText } from "./errors"
import { LanRows } from "./lan-row"
import { ServerExits } from "./servers"
import { ErrorNote, Failed, UdpNote } from "./parts"
import { SpeedDialog } from "./speed-dialog"

const gaugeIcon = <Gauge aria-hidden />
const timerIcon = <Timer aria-hidden />
const codeIcon = <Code aria-hidden />
const warnIcon = <TriangleAlert />

const moreRoutes = (count: number) => t("internetp.vpn.moreRoutes", { count })
const turnOff = (name: string) => t("internetp.vpn.turnOff", { name })

type ImportKind = "conf" | "qr" | "ovpn"

function importTitle(kind: ImportKind): string {
  if (kind === "conf") return t("internet.vpn.add.wireguard.title")
  if (kind === "qr") return t("internet.vpn.add.qr.title")
  return t("internet.vpn.add.openvpn.title")
}

function importDescription(kind: ImportKind): string {
  if (kind === "conf") return t("internet.vpn.add.wireguard.description")
  if (kind === "qr") return t("internet.vpn.add.qr.description")
  return t("internet.vpn.add.openvpn.description")
}

function LoginFields({
  username,
  password,
  passwordHint,
  onUsername,
  onPassword,
}: {
  username: string
  password: string
  passwordHint?: string
  onUsername: (v: string) => void
  onPassword: (v: string) => void
}) {
  return (
    <div className="grid min-w-0 gap-3 sm:grid-cols-2">
      <Field label={t("stash.value.username")}>
        <Input
          value={username}
          maxLength={256}
          dir="ltr"
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => onUsername(e.currentTarget.value)}
        />
      </Field>
      <Field label={t("stash.value.password")} description={passwordHint}>
        <Input
          type="password"
          value={password}
          maxLength={256}
          dir="ltr"
          autoComplete="new-password"
          onChange={(e) => onPassword(e.currentTarget.value)}
        />
      </Field>
    </div>
  )
}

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
  const bitmap = await createImageBitmap(file).catch(() => {
    throw new Error(t("internetp.vpn.import.unreadable"))
  })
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
  const [username, setUsername] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const ovpn = kind === "ovpn"
  const load = (file: File | undefined) => {
    if (!file) return
    setError(undefined)
    if (kind !== "qr") {
      readConfig(file)
        .then((s) => {
          setConfig(s)
          setName((n) => n || fitName(file.name.replace(/\.(conf|ovpn)$/i, "")))
        })
        .catch((e: unknown) => setError(errText(e)))
      return
    }
    decodeQr(file)
      .then(setConfig)
      .catch((e: unknown) => setError(errText(e)))
  }
  const submit = () => {
    setBusy(true)
    setError(undefined)
    const done = ovpn
      ? netExitImportOpenvpn({ name: name.trim(), profile: config, username, password })
      : netExitImport({ name: name.trim(), config })
    done
      .then(() => {
        onDone()
        onClose()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={importTitle(kind)} description={importDescription(kind)}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Field
            label={t("internetp.vpn.import.name")}
            error={nameTooLong(name) ? t("internetp.vpn.import.nameTooLong") : undefined}
          >
            <Input value={name} maxLength={80} dir="auto" onChange={(e) => setName(e.currentTarget.value)} />
          </Field>
          <Field label={kind === "qr" ? t("internetp.vpn.import.image") : t("internetp.vpn.import.file")}>
            <Input
              type="file"
              accept={kind === "conf" ? ".conf,text/plain" : ovpn ? ".ovpn,.conf,text/plain" : "image/*"}
              onChange={(e) => load(e.currentTarget.files?.[0])}
            />
          </Field>
          <Field label={ovpn ? t("internet.vpn.add.openvpn.title") : t("internetp.vpn.import.config")} error={error}>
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
          {ovpn ? (
            <LoginFields username={username} password={password} onUsername={setUsername} onPassword={setPassword} />
          ) : null}
          <div className="flex justify-end gap-2 max-md:*:flex-1">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button
              type="submit"
              variant="primary"
              loading={busy}
              disabled={!name.trim() || nameTooLong(name) || !config.trim()}
            >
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
  const [username, setUsername] = useState(exit.username ?? "")
  const [password, setPassword] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [country, setCountry] = useState(exit.country)
  const [tags, setTags] = useState(exit.tags.join(", "))
  const ovpn = exit.kind === "openvpn"
  const place = exitPlace(country, tags)
  const submit = () => {
    setBusy(true)
    setError(undefined)
    const body: NetExitUpdateRequest = {}
    if (name.trim() !== exit.name) body.name = name.trim()
    if (config.trim()) body.config = config
    if (place.country !== exit.country) body.country = place.country
    if (place.tags.join() !== exit.tags.join()) body.tags = place.tags
    if (ovpn && username && username !== (exit.username ?? "")) body.username = username
    if (ovpn && password) body.password = password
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
          <Field
            label={t("internetp.vpn.import.name")}
            error={nameTooLong(name) ? t("internetp.vpn.import.nameTooLong") : undefined}
          >
            <Input value={name} maxLength={80} dir="auto" onChange={(e) => setName(e.currentTarget.value)} />
          </Field>
          <Field
            label={t("internetp.vpn.edit.country")}
            description={t("internetp.vpn.edit.countryHint")}
            error={place.countryOk ? undefined : t("internetp.vpn.edit.countryWrong")}
          >
            <Input value={country} maxLength={2} dir="ltr" onChange={(e) => setCountry(e.currentTarget.value)} />
          </Field>
          <Field
            label={t("internetp.vpn.edit.tags")}
            description={t("internetp.vpn.edit.tagsHint")}
            error={place.tagsOk ? undefined : t("internetp.vpn.edit.tagsWrong")}
          >
            <Input value={tags} maxLength={300} dir="ltr" onChange={(e) => setTags(e.currentTarget.value)} />
          </Field>
          <Field
            label={t("internetp.vpn.edit.config")}
            description={ovpn ? undefined : t("internetp.vpn.edit.configHint")}
            error={error}
          >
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
          {ovpn ? (
            <LoginFields
              username={username}
              password={password}
              passwordHint={exit.login ? t("mailp.account.field.password.keep") : undefined}
              onUsername={setUsername}
              onPassword={setPassword}
            />
          ) : null}
          <div className="flex justify-end gap-2 max-md:*:flex-1">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button
              type="submit"
              variant="primary"
              loading={busy}
              disabled={!name.trim() || nameTooLong(name) || !place.countryOk || !place.tagsOk}
            >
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
        <div className="flex justify-end gap-2 max-md:*:flex-1">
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

function DeviceStatus({ device }: { device: Device | undefined }) {
  const status = useQuery("net:apply", () => netApplyStatus(), 30_000)
  const s = status.data
  if (!s || (!s.error && s.warnings.length === 0)) return null
  return (
    <section className="grid min-w-0 gap-2">
      <Callout
        tone={s.error ? "danger" : "warn"}
        icon={warnIcon}
        title={<bdi>{device?.name ?? t("apps.device.label")}</bdi>}
      >
        <ul className="grid gap-0.5">
          {s.error ? <li>{applyErrorText(s.error)}</li> : null}
          {s.held.length > 0 ? (
            <li>
              <bdi>{t("internetp.applyError.partialApps", { apps: s.held.join(", ") })}</bdi>
            </li>
          ) : null}
          {s.warnings.map((w) => (
            <li key={w}>{warningText(w)}</li>
          ))}
        </ul>
      </Callout>
    </section>
  )
}

export interface VpnViewProps {
  exits: readonly ExitView[]
  safety: SafetyView | undefined
  safetyError: Error | undefined
  onSafetyRetry: () => void
  device: Device | undefined
  names: RouteNames
  onExitsChanged: () => void
  onSafety: (patch: Partial<SafetyView>) => void
}

function SafetyGroup({ safety, onSafety }: { safety: SafetyView; onSafety: (patch: Partial<SafetyView>) => void }) {
  const reconnectList = reconnectOptions(safety.reconnect)
  return (
    <SettingsGroup title={t("internet.vpn.safety.title")}>
      <SettingsRow
        label={t("internet.vpn.safety.killSwitch.label")}
        description={t("internet.vpn.safety.killSwitch.description")}
      >
        <Switch
          aria-label={t("internet.vpn.safety.killSwitch.label")}
          checked={safety.killSwitch}
          onCheckedChange={(killSwitch) => onSafety({ killSwitch })}
        />
      </SettingsRow>
      <SettingsRow label={t("internet.vpn.safety.dns.label")} description={t("internet.vpn.safety.dns.description")}>
        <Switch
          aria-label={t("internet.vpn.safety.dns.label")}
          checked={safety.vpnDns}
          onCheckedChange={(vpnDns) => onSafety({ vpnDns })}
        />
      </SettingsRow>
      <SettingsRow label={t("internet.vpn.safety.reconnect.label")}>
        <SettingsSelect
          label={t("internet.vpn.safety.reconnect.label")}
          value={reconnectLabel(safety.reconnect)}
          options={reconnectList.map(reconnectLabel)}
          onValueChange={(v) => {
            const reconnect = reconnectValue(v, reconnectList)
            if (reconnect !== undefined) onSafety({ reconnect })
          }}
        />
      </SettingsRow>
      <LanRows safety={safety} onSafety={onSafety} />
    </SettingsGroup>
  )
}

export function VpnView({
  exits: all,
  safety,
  safetyError,
  onSafetyRetry,
  device,
  names,
  onExitsChanged,
  onSafety,
}: VpnViewProps) {
  const now = useNow(5_000)
  const exits = all.filter((e) => !isMachine(e))
  const [importing, setImporting] = useState<ImportKind>()
  const [editing, setEditing] = useState<ExitView>()
  const [removing, setRemoving] = useState<ExitView>()
  const [showing, setShowing] = useState<ExitView>()
  const [measuring, setMeasuring] = useState<ExitView>()
  const [probing, setProbing] = useState<Record<string, boolean>>({})
  const [busy, setBusy] = useState<Record<string, boolean>>({})
  const [error, setError] = useState<string>()
  const toggle = (e: ExitView) => {
    setError(undefined)
    setBusy((b) => ({ ...b, [e.id]: true }))
    netExitUpdate({ id: e.id }, { enabled: !e.enabled })
      .then(onExitsChanged)
      .catch((err: unknown) => setError(errText(err)))
      .finally(() => setBusy((b) => ({ ...b, [e.id]: false })))
  }
  const probe = (e: ExitView) => {
    setError(undefined)
    setProbing((p) => ({ ...p, [e.id]: true }))
    netExitProbe({ id: e.id })
      .catch((err: unknown) => setError(errText(err)))
      .finally(() => {
        setProbing((p) => ({ ...p, [e.id]: false }))
        onExitsChanged()
      })
  }
  const steered = all.some((e) => e.routes.length > 0)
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
      disabled: !barcodeDetector(),
    },
    {
      id: "ovpn",
      icon: <FileText />,
      title: t("internet.vpn.add.openvpn.title"),
      description: t("internet.vpn.add.openvpn.description"),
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
  return (
    <>
      <DeviceStatus device={device} />
      <ErrorNote text={error} />
      <ServerExits exits={all} device={device} names={names} />
      {exits.length === 0 ? (
        <Empty title={t("internetp.vpn.empty.title")} description={t("internetp.vpn.empty.description")} />
      ) : (
        <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(18rem,1fr))] gap-3">
          {exits.map((e) => {
            const status = cardStatus(e)
            return (
              <VpnConnectionCard
                {...kitProps.vpnConnectionCard}
                labels={
                  status === "error"
                    ? { ...kitProps.vpnConnectionCard.labels, connect: turnOff }
                    : kitProps.vpnConnectionCard.labels
                }
                moreRoutes={moreRoutes}
                key={e.id}
                name={e.name}
                kind={kindLabel(e.kind)}
                endpoint={e.endpoint}
                status={status}
                statusText={statusText(e, probing[e.id])}
                handshake={status === "offline" ? undefined : ago(e.handshakeAt, now)}
                received={e.rx > 0 ? bytes(e.rx) : undefined}
                sent={e.tx > 0 ? bytes(e.tx) : undefined}
                routes={routeLabels(e.routes, names)}
                disabled={busy[e.id] === true}
                onConnect={() => toggle(e)}
                onDisconnect={() => toggle(e)}
                onEdit={() => setEditing(e)}
                onRemove={() => setRemoving(e)}
                menuItems={
                  <>
                    <DropdownMenuItem
                      onSelect={() => probe(e)}
                      disabled={status !== "online" || probing[e.id] === true}
                    >
                      {timerIcon}
                      {t("internetp.vpn.menu.latency")}
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => setMeasuring(e)} disabled={status !== "online"}>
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
          if (id === "conf" || id === "qr" || id === "ovpn") setImporting(id)
        }}
      />
      {steered ? <UdpNote /> : null}
      {safety ? (
        <SafetyGroup safety={safety} onSafety={onSafety} />
      ) : safetyError ? (
        <Failed error={safetyError} onRetry={onSafetyRetry} />
      ) : (
        <Skeleton className="h-32" />
      )}
      {importing ? (
        <ImportDialog kind={importing} onClose={() => setImporting(undefined)} onDone={onExitsChanged} />
      ) : null}
      {editing ? <EditDialog exit={editing} onClose={() => setEditing(undefined)} onDone={onExitsChanged} /> : null}
      {removing ? (
        <RemoveDialog exit={removing} onClose={() => setRemoving(undefined)} onDone={onExitsChanged} />
      ) : null}
      {showing ? <ConfigDialog exit={showing} onClose={() => setShowing(undefined)} /> : null}
      {measuring ? (
        <SpeedDialog exit={measuring} onClose={() => setMeasuring(undefined)} onDone={onExitsChanged} />
      ) : null}
    </>
  )
}
