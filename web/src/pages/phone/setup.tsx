import { SetupList, type SetupItem } from "@popcan/ui"
import {
  Bell,
  Camera,
  Eye,
  Globe,
  HardDrive,
  HardDriveDownload,
  House,
  Puzzle,
  Save,
  ScrollText,
  Server,
  ShieldCheck,
  Smartphone,
  Users,
} from "lucide-react"
import type { BackupStatus, OwnBackupStatus, DevicePrefs, ExitView, RulesView, AppPhone } from "../../api/api.gen"
import { backupsOwnStatus, backupsStatus, netExits, netRulesGet } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { storagePercent } from "../../lib/devices-model"
import { bytes, when } from "../../lib/format"
import { useSettings, type Settings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { useQuery, type Query } from "../../lib/use-query"
import { useReloadOn } from "../apps/parts"
import { keyUnsaved } from "../backups-model"
import { momentOf } from "../backups/bits"
import { blockedText } from "../backups/words"
import { cardStatus, DIRECT, exitChoices, isMachine, machineAway } from "../internet/exits-model"
import { defaultProblem, referencedExits } from "../internet/route-model"
import { machinesOn } from "../machines/model"
import { phonePath } from "../phone-view"
import type { PhoneProps } from "./parts"

const LOOK_MS = 60_000
const FULL = 95

type Read<T> = Pick<Query<T>, "data" | "error">

export interface SetupData {
  phone: AppPhone
  prefs: DevicePrefs | undefined
  settings: Pick<Settings, "ready" | "error" | "get">
  rules: Read<RulesView>
  exits: Read<ExitView[]>
  backups: Read<OwnBackupStatus>
  copies: Read<BackupStatus>
}

type Told = Pick<SetupItem, "value" | "description" | "warning">

const lost = (...q: { data?: unknown; error?: unknown }[]): Told | undefined =>
  q.some((x) => x.error && !x.data) ? { warning: t("apps.phone.setup.failed") } : undefined

function internet({ rules, exits }: SetupData): Told {
  if (!rules.data || !exits.data) return lost(rules, exits) ?? {}
  const way = rules.data.default || DIRECT
  const down = exits.data.filter((e) => !isMachine(e) && cardStatus(e) === "error").length
  return {
    value: exitChoices(exits.data, referencedExits(rules.data)).find((c) => c.id === way)?.label,
    description: t("apps.phone.setup.internet.rules", { count: rules.data.rules.filter((r) => r.enabled).length }),
    warning:
      defaultProblem(rules.data.problems) ??
      (exits.data.some((e) => e.id === way && machineAway(e)) ? t("internetp.exit.default") : undefined) ??
      (down > 0 ? t("apps.phone.setup.internet.down", { count: down }) : undefined),
  }
}

function backupWarning(b: OwnBackupStatus): string | undefined {
  if (b.blocked === "key") return t("apps.phone.setup.backups.key")
  if (b.blocked) return t(blockedText(b.blocked))
  if (b.last?.status === "failed") return t("apps.phone.setup.backups.failed")
  if (!b.next) return t("apps.phone.setup.backups.off")
  if (!b.last) return t("apps.phone.setup.backups.none")
  return keyUnsaved(b) ? t("home.needs.key.title") : undefined
}

function backups({ backups: q }: SetupData, now: number): Told {
  if (!q.data) return lost(q) ?? {}
  const { last } = q.data
  return {
    value:
      last?.status === "running"
        ? t("backups.status.running")
        : last?.status === "done"
          ? when(last.created, now)
          : undefined,
    warning: backupWarning(q.data),
  }
}

function permissions({ settings, prefs }: SetupData): Told {
  const description = t("apps.phone.newApps.line")
  if (!settings.ready) return lost(settings) ?? { description }
  const own = prefs?.grantPermissions ?? "default"
  const give = own === "default" ? settings.get("apps.grantAll") === "true" : own === "all"
  return { value: t(give ? "apps.phone.setup.permissions.give" : "apps.phone.setup.permissions.ask"), description }
}

const READING: Readonly<Record<string, MessageKey>> = {
  hidden: "settings.accessibility.reading.hidden.label",
  visible: "settings.accessibility.reading.visible.label",
  off: "settings.accessibility.reading.off.label",
}

/** Every part of the phone's setup, the four everyday ones first. */
export function setupItems(d: SetupData, now: number): SetupItem[] {
  const { usedBytes, allBytes } = d.phone
  const known = usedBytes !== undefined && allBytes ? { usedBytes, allBytes } : undefined
  const status = d.copies.data
  const reading = READING[d.settings.get("a11y.reading")]
  return [
    { id: "internet", label: t("shell.section.network"), icon: <Globe />, href: "/internet", ...internet(d) },
    {
      id: "backups",
      label: t("shell.section.backups"),
      icon: <HardDriveDownload />,
      href: "/backups",
      ...backups(d, now),
    },
    {
      id: "permissions",
      label: t("apps.phone.setup.permissions.title"),
      icon: <ShieldCheck />,
      href: phonePath("new-apps"),
      ...permissions(d),
    },
    {
      id: "android",
      label: t("apps.phone.android.title"),
      icon: <Smartphone />,
      href: phonePath("android"),
      description: t("apps.phone.android.line"),
      value:
        known && t("apps.phone.setup.android.free", { size: bytes(Math.max(0, known.allBytes - known.usedBytes)) }),
    },
    {
      id: "screen",
      label: t("apps.phone.screen.title"),
      icon: <House />,
      href: phonePath("screen"),
      description: t("apps.phone.screen.line"),
    },
    {
      id: "reading",
      label: t("apps.phone.reading.title"),
      icon: <Eye />,
      href: "/settings/accessibility",
      description: t("apps.phone.reading.text"),
      value: reading && t(reading),
    },
    {
      id: "notifications",
      label: t("apps.phone.notes.title"),
      icon: <Bell />,
      href: phonePath("notifications"),
      description: t("apps.phone.notes.line"),
    },
    {
      id: "services",
      label: t("apps.phone.services.title"),
      icon: <Puzzle />,
      href: phonePath("services"),
      description: t("apps.phone.services.line"),
    },
    {
      id: "profiles",
      label: t("apps.phone.profiles.title"),
      icon: <Users />,
      href: phonePath("profiles"),
      description: t("apps.phone.profiles.line"),
    },
    {
      id: "copies",
      label: t("apps.phone.copies.title"),
      icon: <Save />,
      href: phonePath("copies"),
      ...(lost(d.copies) ?? {
        description: status?.phoneCopy
          ? t("apps.phone.copies.last", { time: momentOf(status.phoneCopy, now) })
          : status && t("apps.phone.copies.empty"),
      }),
    },
    {
      id: "space",
      label: t("apps.phone.space.title"),
      icon: <HardDrive />,
      href: phonePath("space"),
      description: known && t("apps.phone.space.used", { used: bytes(known.usedBytes), total: bytes(known.allBytes) }),
      warning:
        known && (storagePercent(known.usedBytes, known.allBytes) ?? 0) >= FULL
          ? t("apps.phone.space.full")
          : undefined,
    },
    {
      id: "camera",
      label: t("apps.phone.camera.title"),
      icon: <Camera />,
      href: phonePath("camera"),
      description: t("apps.phone.camera.line"),
    },
    ...(machinesOn(d.settings)
      ? [
          {
            id: "server",
            label: t("machines.phone.place.title"),
            icon: <Server />,
            href: phonePath("server"),
            description: t("machines.phone.place.line"),
          },
        ]
      : []),
    {
      id: "logs",
      label: t("devices.logs.title"),
      icon: <ScrollText />,
      href: phonePath("logs"),
      description: t("apps.phone.logs.line"),
    },
  ]
}

const labels = { ...kitProps.setupList.labels, more: (count: number) => t("apps.phone.setup.more", { count }) }

export function PhoneSetup({ device, overview, prefs }: PhoneProps) {
  const now = useNow(LOOK_MS)
  const settings = useSettings()
  const rules = useQuery("net:rules", () => netRulesGet(), LOOK_MS)
  const exits = useQuery("net:exits", () => netExits(), LOOK_MS)
  const own = useQuery("backups-own-status", () => backupsOwnStatus(), LOOK_MS)
  const copies = useQuery("backups-status", () => backupsStatus(), LOOK_MS)
  useReloadOn(device.work?.kind, copies.reload)
  const items = setupItems({ phone: overview.phone, prefs, settings, rules, exits, backups: own, copies }, now)
  return <SetupList title={t("apps.phone.setup.title")} items={items} labels={labels} />
}
