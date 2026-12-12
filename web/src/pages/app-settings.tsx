import {
  Button,
  LevelSelect,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
  SpendBreakdown,
  Switch,
  Tag,
  type SpendItem,
} from "@popcan/ui"
import { RotateCcw } from "lucide-react"
import { useState } from "react"
import {
  devicesAppsAccess,
  devicesAppsAccessSet,
  devicesAppsPermissions,
  devicesAppsPermissionsSet,
  devicesAppsSize,
  type DeviceAppAccessSet,
} from "../api/api.gen"
import { t, tOr } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import {
  allowedLevels,
  BATTERY,
  isBattery,
  isLevel,
  LEVEL_TONES,
  sizeTotal,
  toMiB,
  type Group,
} from "../lib/app-settings"
import type { Entry } from "../lib/apps"
import { bytes } from "../lib/format"
import { useQuery } from "../lib/use-query"

const SPECIAL_ROWS = [
  { key: "exactAlarm", requested: "exactAlarmRequested" },
  { key: "hibernation", requested: undefined },
  { key: "fullScreen", requested: "fullScreenRequested" },
  { key: "allFiles", requested: "allFilesRequested" },
] as const

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : t("app.error")
}

function Alert({ text }: { text: string | undefined }) {
  return text ? (
    <p role="alert" className="px-3 py-2 text-sm text-danger">
      {text}
    </p>
  ) : null
}

export function AppSizeBreakdown({
  entry,
  version,
  onClearData,
  onClearCache,
}: {
  entry: Entry
  version: number
  onClearData: () => void
  onClearCache: () => void
}) {
  const size = useQuery(`apps-size:${entry.device}:${entry.pkg}:${version}`, () =>
    devicesAppsSize({ id: entry.device, package: entry.pkg }),
  )
  const s = size.data
  if (!s) return null
  const items: SpendItem[] = [
    { id: "app", label: t("apps.storage.app"), value: toMiB(s.app), tone: "primary" },
    {
      id: "data",
      label: t("apps.storage.data"),
      value: toMiB(s.data),
      tone: "agent",
      action: (
        <Button
          size="sm"
          variant="danger-ghost"
          disabled={s.data === 0 || entry.system}
          title={s.data === 0 ? t("apps.storage.noData") : undefined}
          onClick={onClearData}
        >
          {t("apps.storage.clearData")}
        </Button>
      ),
    },
    {
      id: "cache",
      label: t("apps.storage.cache"),
      value: toMiB(s.cache),
      tone: "warn",
      action: (
        <Button
          size="sm"
          disabled={s.cache === 0}
          title={s.cache === 0 ? t("apps.storage.cacheEmpty") : undefined}
          onClick={onClearCache}
        >
          {t("apps.storage.clearCache")}
        </Button>
      ),
    },
  ]
  return (
    <div className="grid min-w-0 gap-1.5">
      <span className="text-xs text-muted-foreground tabular-nums">
        {t("apps.storage.total", { size: bytes(sizeTotal(s)) })}
      </span>
      <SpendBreakdown
        {...kitProps.spendBreakdown}
        items={items}
        label={t("apps.storage.title")}
        format={(v) => bytes(v * (1 << 20))}
        showShares={false}
        emptyText={t("apps.storage.empty")}
      />
    </div>
  )
}

export function PermissionsGroup({ entry }: { entry: Entry }) {
  const perms = useQuery(`apps-perms:${entry.device}:${entry.pkg}`, () =>
    devicesAppsPermissions({ id: entry.device, package: entry.pkg }),
  )
  const [error, setError] = useState<string>()
  const set = (group: Group, level: string) => {
    if (!isLevel(level) && level !== "default") return
    setError(undefined)
    devicesAppsPermissionsSet({ id: entry.device, package: entry.pkg, group }, { level })
      .then(perms.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const p = perms.data
  const used = p?.permissions ?? []
  const unused = p?.notRequested ?? []
  return (
    <SettingsGroup
      title={t("apps.permissions.title")}
      action={
        used.length > 0 ? (
          <span className="text-xs text-muted-foreground">{t("apps.permissions.askedFor")}</span>
        ) : undefined
      }
    >
      {p && used.length === 0 ? <SettingsRow label={t("apps.permissions.none")} /> : null}
      {used.map((e) => {
        const label = t(`apps.permission.${e.group}`)
        return (
          <SettingsRow
            key={e.group}
            label={label}
            description={
              e.origin || e.refused ? (
                <>
                  {e.origin ? (
                    <Tag size="sm" tone={e.origin === "popcan" ? "primary" : "neutral"}>
                      {t(`apps.permissions.origin.${e.origin}`)}
                    </Tag>
                  ) : null}
                  {e.refused ? (
                    <Tag size="sm" tone="warn">
                      {t("apps.permissions.refused")}
                    </Tag>
                  ) : null}
                </>
              ) : undefined
            }
          >
            {e.origin === "owner" && !e.fixed ? (
              <Button
                size="sm"
                variant="ghost"
                aria-label={t("apps.permissions.resetLabel", { permission: label })}
                title={t("apps.permissions.reset")}
                onClick={() => set(e.group, "default")}
              >
                <RotateCcw aria-hidden />
              </Button>
            ) : null}
            <LevelSelect
              {...kitProps.levelSelect}
              label={label}
              value={e.level}
              options={allowedLevels(e.levels).map((l) => ({
                value: l,
                label: t(`apps.level.${l}`),
                tone: LEVEL_TONES[l],
              }))}
              onValueChange={(level) => set(e.group, level)}
              disabled={e.fixed}
            />
          </SettingsRow>
        )
      })}
      {unused.length > 0 ? (
        <div className="min-w-0 px-3 py-2 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {t("apps.permissions.notAskedFor", { list: unused.map((g) => tOr(`apps.permission.${g}`, g)).join(", ") })}
        </div>
      ) : null}
      <Alert text={error ?? (perms.error ? t("app.error") : undefined)} />
    </SettingsGroup>
  )
}

export function SpecialAccessGroup({ entry }: { entry: Entry }) {
  const access = useQuery(`apps-access:${entry.device}:${entry.pkg}`, () =>
    devicesAppsAccess({ id: entry.device, package: entry.pkg }),
  )
  const [error, setError] = useState<string>()
  const set = (patch: DeviceAppAccessSet) => {
    setError(undefined)
    devicesAppsAccessSet({ id: entry.device, package: entry.pkg }, patch)
      .then(access.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const a = access.data
  const domains = a?.verifiedDomains ?? []
  return (
    <SettingsGroup title={t("apps.special.title")}>
      <SettingsRow label={t("apps.special.battery.label")}>
        <SegmentedControl
          aria-label={t("apps.special.battery.label")}
          value={a?.battery ?? ""}
          onValueChange={(v) => {
            if (isBattery(v)) set({ battery: v })
          }}
        >
          {BATTERY.map((b) => (
            <SegmentedControlItem key={b} value={b} disabled={!a}>
              {t(`apps.special.battery.${b}`)}
            </SegmentedControlItem>
          ))}
        </SegmentedControl>
      </SettingsRow>
      <SettingsRow label={t("apps.special.backgroundData")}>
        <Switch
          aria-label={t("apps.special.backgroundData")}
          checked={a?.backgroundData ?? false}
          disabled={!a}
          onCheckedChange={(backgroundData) => set({ backgroundData })}
        />
      </SettingsRow>
      <SettingsRow label={t("apps.special.overlay")}>
        <Switch
          aria-label={t("apps.special.overlay")}
          checked={a?.overlay ?? false}
          disabled={!a || (!a.overlayRequested && !a.overlay)}
          onCheckedChange={(overlay) => set({ overlay })}
        />
      </SettingsRow>
      <SettingsRow label={t("apps.special.unknownApps")}>
        <Switch
          aria-label={t("apps.special.unknownApps")}
          checked={a?.installUnknown ?? false}
          disabled={!a || (!a.installUnknownRequested && !a.installUnknown)}
          onCheckedChange={(installUnknown) => set({ installUnknown })}
        />
      </SettingsRow>
      {SPECIAL_ROWS.map(({ key, requested }) => {
        const value = a?.[key]
        if (value === undefined) return null
        const label = t(`apps.special.${key}`)
        return (
          <SettingsRow key={key} label={label}>
            <Switch
              aria-label={label}
              checked={value}
              disabled={!a || (requested !== undefined && !a[requested] && !value)}
              onCheckedChange={(on) => set({ [key]: on })}
            />
          </SettingsRow>
        )
      })}
      <SettingsRow
        label={t("apps.special.links.label")}
        description={domains.length > 0 ? domains.join(", ") : t("apps.special.links.none")}
      >
        <Switch
          aria-label={t("apps.special.links.label")}
          checked={a?.openLinks ?? false}
          disabled={!a}
          onCheckedChange={(openLinks) => set({ openLinks })}
        />
      </SettingsRow>
      <Alert text={error ?? (access.error ? t("app.error") : undefined)} />
    </SettingsGroup>
  )
}
