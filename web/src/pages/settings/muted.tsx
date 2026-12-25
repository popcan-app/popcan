import { Button, SettingsGroup, SettingsRow } from "@popcan/ui"
import { useState } from "react"
import { inboxGrantRevoke, inboxGrantsList, inboxMutesList, inboxUnmute } from "../../api/api.gen"
import { t } from "../../i18n"
import { shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"

export function InboxSettings() {
  const mutes = useQuery("inbox-mutes", () => inboxMutesList())
  const grants = useQuery("inbox-grants", () => inboxGrantsList())
  const [error, setError] = useState<string>()
  const act = (p: Promise<unknown>, reload: () => void) => {
    setError(undefined)
    p.then(reload).catch(() => setError(t("inbox.error")))
  }
  return (
    <>
      <SettingsGroup title={t("inbox.prefs.muted.title")}>
        <Loaded q={mutes}>
          {(list) =>
            list.length === 0 ? (
              <SettingsRow label={t("inbox.prefs.muted.none")} />
            ) : (
              list.map((m) => (
                <SettingsRow
                  key={m.senderKey}
                  label={<bdi className="min-w-0 truncate">{m.sender || m.senderKey}</bdi>}
                  description={t("inbox.prefs.since", { date: shortDate(m.createdAt) })}
                >
                  <Button onClick={() => act(inboxUnmute({ key: m.senderKey }), mutes.reload)}>
                    {t("inbox.prefs.unmute")}
                  </Button>
                </SettingsRow>
              ))
            )
          }
        </Loaded>
      </SettingsGroup>
      <SettingsGroup title={t("inbox.prefs.always.title")}>
        <Loaded q={grants}>
          {(list) =>
            list.length === 0 ? (
              <SettingsRow label={t("inbox.prefs.always.none")} />
            ) : (
              list.map((g) => (
                <SettingsRow
                  key={g.key}
                  label={<bdi className="min-w-0 truncate">{g.title}</bdi>}
                  description={<bdi>{g.sender}</bdi>}
                >
                  <Button variant="danger-ghost" onClick={() => act(inboxGrantRevoke({ key: g.key }), grants.reload)}>
                    {t("inbox.prefs.revoke")}
                  </Button>
                </SettingsRow>
              ))
            )
          }
        </Loaded>
      </SettingsGroup>
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
    </>
  )
}
