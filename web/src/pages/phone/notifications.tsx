import { Button, Empty, LoadError, Panel, SettingsGroup, SettingsRow, Skeleton, Switch } from "@popcan/ui"
import { Bell } from "lucide-react"
import { devicesNotificationsDismiss, devicesNotificationsList, devicesNotificationsOpen } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { copyOf } from "../../lib/app-settings"
import { appPath, noteApp, noteName } from "../apps-model"
import { phonePath } from "../phone-view"
import { ErrorLine, useAct } from "../../lib/act"
import { Page, useGoOn, useReloadOn } from "../apps/parts"
import { NeedsPhone, PhoneHead, type PhoneProps } from "./parts"
import { ReadBefore } from "./read-before"

const SAFETY_MS = 15_000
const bellIcon = <Bell />

export function NotificationsPage({ overview, live, prefs, setPrefs, prefsError, reload }: PhoneProps) {
  const now = useNow(60_000)
  const goOn = useGoOn()
  const notes = useQuery(
    `device-notes:${live}`,
    () => (live ? devicesNotificationsList() : Promise.resolve([])),
    live ? SAFETY_MS : 0,
  )
  useReloadOn(overview, notes.reload)
  const { busy, error, act } = useAct(notes.reload)
  const list = (notes.data ?? []).toSorted((a, b) => b.postTime - a.postTime)
  return (
    <>
      <PhoneHead title={t("apps.phone.notes.title")} />
      <Page>
        <SettingsGroup>
          <SettingsRow label={t("apps.phone.notes.forward")} description={t("apps.phone.notes.forwardText")}>
            <Switch
              aria-label={t("apps.phone.notes.forward")}
              checked={prefs?.forwardNotifications ?? false}
              disabled={!prefs}
              onCheckedChange={(forwardNotifications) => setPrefs({ forwardNotifications })}
            />
          </SettingsRow>
        </SettingsGroup>
        <ErrorLine text={prefsError ?? error} />
        {live && <ReadBefore what="notifications" />}
        {!live ? (
          <NeedsPhone overview={overview} reload={reload} text={t("apps.phone.notes.needsPhone")} />
        ) : notes.error && !notes.data ? (
          <LoadError {...kitProps.loadError} onRetry={notes.reload} />
        ) : !notes.data ? (
          <Skeleton className="h-40 w-full rounded-xl" />
        ) : list.length === 0 ? (
          <Empty title={t("devices.notifications.empty")} description={t("apps.phone.notes.emptyText")} />
        ) : (
          <Panel>
            {list.map((n) => (
              <SettingsRow
                key={n.key}
                icon={bellIcon}
                label={n.title || n.conversationTitle || noteName(n)}
                description={
                  <span className="block [overflow-wrap:anywhere]" dir="auto">
                    {n.bigText || n.text}
                    <span className="block">
                      {noteName(n)} · {when(Math.floor(n.postTime / 1000), now)}
                    </span>
                  </span>
                }
              >
                {n.hasContentIntent ? (
                  <Button
                    size="sm"
                    loading={busy === `open:${n.key}`}
                    disabled={busy !== undefined}
                    onClick={() =>
                      act(`open:${n.key}`, async () => {
                        await devicesNotificationsOpen({ key: n.key, ...copyOf(n) })
                        goOn(
                          overview.apps.some((a) => a.app === noteApp(n))
                            ? appPath(noteApp(n))
                            : phonePath("screen", 0),
                        )
                      })
                    }
                  >
                    {t("devices.notifications.open")}
                  </Button>
                ) : null}
                {n.clearable ? (
                  <Button
                    size="sm"
                    loading={busy === `drop:${n.key}`}
                    disabled={busy !== undefined}
                    onClick={() =>
                      act(`drop:${n.key}`, () => devicesNotificationsDismiss({ key: n.key, ...copyOf(n) }))
                    }
                  >
                    {t("devices.notifications.dismiss")}
                  </Button>
                ) : null}
              </SettingsRow>
            ))}
          </Panel>
        )}
      </Page>
    </>
  )
}
