import { useMemo } from "react"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import type { BodyProps } from "../settings/body"
import { useHead } from "../settings/head"
import { Flip, Group, NoRows, OpenRow } from "../settings/quiet"
import { noAccounts } from "../server-apps/model"
import { useQuery } from "../../lib/use-query"
import { serverAppsGet, type ServerApp } from "../../api/api.gen"
import { listed } from "../machines/model"
import { setApp, useHousehold } from "./data"
import { accountOf, lettingIn, loginTrouble, stateLine } from "./model"
import { INVITE } from "./paths"

/** Whoever gets into an app without accounts has all of it, and the shared folders it sees. */
function NoAccounts({ app }: { app: ServerApp }) {
  const { data, error } = useQuery(`people-app:${app.id}`, () => serverAppsGet({ app: app.id }))
  if (!data && !error) return null
  const shared = data?.shared ?? []
  return (
    <p role="note" className="max-w-[62ch] text-base text-pretty">
      {shared.includes(".")
        ? t("people.app.noAccountsAll")
        : shared.length > 0
          ? t("people.app.noAccountsFiles", { names: listed(shared) })
          : t("people.app.noAccounts")}
    </p>
  )
}

/** Who may open one app. */
export function AppPeople({ now, item }: BodyProps) {
  const q = useHousehold()
  const app = q.data?.apps.find((a) => a.id === item)
  const title = app?.title
  useHead(useMemo(() => ({ title, description: t("people.apps.hint") }), [title]))
  return (
    <Loaded q={q}>
      {({ people }) =>
        app ? (
          <>
            {noAccounts(app) ? (
              <NoAccounts app={app} />
            ) : lettingIn(app) ? (
              <p role="note" className="max-w-[62ch] text-base text-pretty">
                {lettingIn(app)}
              </p>
            ) : null}
            <Group title={t("people.list.title")} description={t("people.one.appsHint")}>
              {people.length === 0 ? <NoRows>{t("people.empty")}</NoRows> : null}
              {people.map((p) => (
                <Flip
                  key={p.id}
                  label={<bdi>{p.name}</bdi>}
                  hint={
                    loginTrouble(accountOf(p, app.id), p.name) ? (
                      <>
                        <span className="block">{stateLine(p, now)}</span>
                        <span className="block">{loginTrouble(accountOf(p, app.id), p.name)}</span>
                      </>
                    ) : (
                      stateLine(p, now)
                    )
                  }
                  name={t("people.app.may", { name: p.name, app: app.title })}
                  checked={p.apps.includes(app.id)}
                  onChange={(on) => void attempt(() => setApp(p.id, app.id, on).finally(q.reload))}
                />
              ))}
              <OpenRow label={t("people.invite.title")} href={INVITE} />
            </Group>
          </>
        ) : (
          <NoRows>{t("people.app.gone")}</NoRows>
        )
      }
    </Loaded>
  )
}
