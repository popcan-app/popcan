import {
  Button,
  AppAccessRow,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
  SpendBreakdown,
  Skeleton,
  Switch,
  type SpendItem,
} from "@popcan/ui"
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
  batteryChoices,
  copyOf,
  isBattery,
  isLevel,
  sizeTotal,
  toMiB,
  type Group,
} from "../lib/app-settings"
import { bytes } from "../lib/format"
import { useQuery } from "../lib/use-query"
import { errorText } from "./apps-model"

const SPECIAL_ROWS = [
  { key: "exactAlarm", requested: "exactAlarmRequested" },
  { key: "hibernation", requested: undefined },
  { key: "fullScreen", requested: "fullScreenRequested" },
  { key: "allFiles", requested: "allFilesRequested" },
] as const

export interface AppEntry {
  pkg: string
  /** The profile of a copy, 0 for the main app */
  user: number
  system: boolean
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
  entry: AppEntry
  version: number
  onClearData: () => void
  onClearCache: () => void
}) {
  const size = useQuery(`apps-size:${entry.pkg}:${entry.user}:${version}`, () =>
    devicesAppsSize({ package: entry.pkg, ...copyOf(entry) }),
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

export function PermissionRows({ entry, lost }: { entry: AppEntry; lost: string | undefined }) {
  const perms = useQuery(`apps-perms:${entry.pkg}:${entry.user}`, () =>
    devicesAppsPermissions({ package: entry.pkg, ...copyOf(entry) }),
  )
  const [error, setError] = useState<{ group: Group; text: string }>()
  const [busy, setBusy] = useState<Group>()
  const set = (group: Group, level: string) => {
    if (!isLevel(level) && level !== "default") return
    setError(undefined)
    setBusy(group)
    devicesAppsPermissionsSet({ package: entry.pkg, group, ...copyOf(entry) }, { level })
      .then(perms.reload)
      .catch((err: unknown) => setError({ group, text: errorText(err) }))
      .finally(() => setBusy(undefined))
  }
  const p = perms.data
  if (!p) return perms.error ? <Alert text={errorText(perms.error)} /> : <Skeleton className="h-24 w-full" />
  const used = p.permissions
  const unused = p.notRequested ?? []
  return (
    <>
      {used.length === 0 ? <p className="py-2.5 text-sm text-muted-foreground">{t("apps.permissions.none")}</p> : null}
      {used.map((e) => (
        <AppAccessRow
          {...kitProps.appAccessRow}
          key={e.group}
          label={t(`apps.permission.${e.group}`)}
          description={
            e.refused
              ? t("apps.permissions.refused")
              : e.origin && e.origin !== "owner"
                ? t(`apps.permissions.origin.${e.origin}`)
                : undefined
          }
          options={allowedLevels(e.levels).map((l) => ({ value: l, label: t(`apps.level.${l}`) }))}
          value={e.level}
          onValueChange={(level) => set(e.group, level)}
          onReset={e.origin === "owner" && !e.fixed && !lost ? () => set(e.group, "default") : undefined}
          pending={busy === e.group}
          disabledReason={lost ?? (e.fixed ? t("apps.permissions.fixed") : undefined)}
          error={error?.group === e.group ? error.text : undefined}
        />
      ))}
      {unused.length > 0 ? (
        <p className="min-w-0 border-t border-border py-2.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {t("apps.permissions.notAskedFor", { list: unused.map((g) => tOr(`apps.permission.${g}`, g)).join(", ") })}
        </p>
      ) : null}
    </>
  )
}

export function SpecialAccessGroup({ entry }: { entry: AppEntry }) {
  const access = useQuery(`apps-access:${entry.pkg}:${entry.user}`, () =>
    devicesAppsAccess({ package: entry.pkg, ...copyOf(entry) }),
  )
  const [error, setError] = useState<string>()
  const set = (patch: DeviceAppAccessSet) => {
    setError(undefined)
    devicesAppsAccessSet({ package: entry.pkg, ...copyOf(entry) }, patch)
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
          {batteryChoices(entry.user, a?.battery).map((b) => (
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
