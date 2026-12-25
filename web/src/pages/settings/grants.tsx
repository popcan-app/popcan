import { Button, SettingsGroup, SettingsRow } from "@popcan/ui"
import { useState } from "react"
import { inboxGrantRevoke, inboxGrantsList } from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"

export function Grants() {
  const grants = useQuery("inbox-grants", () => inboxGrantsList())
  const [error, setError] = useState<string>()
  const act = (p: Promise<unknown>, reload: () => void) => {
    setError(undefined)
    p.then(reload).catch(() => setError(t("inbox.error")))
  }
  return (
    <>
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
