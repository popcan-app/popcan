import { useMemo } from "react"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import type { BodyProps } from "../settings/body"
import { useHead } from "../settings/head"
import { Flip, Group, NoRows, OpenRow } from "../settings/quiet"
import { setApp, useHousehold } from "./data"
import { stateLine } from "./model"
import { INVITE } from "./paths"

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
          <Group title={t("people.list.title")} description={t("people.one.appsHint")}>
            {people.length === 0 ? <NoRows>{t("people.empty")}</NoRows> : null}
            {people.map((p) => (
              <Flip
                key={p.id}
                label={<bdi>{p.name}</bdi>}
                hint={stateLine(p, now)}
                name={t("people.app.may", { name: p.name, app: app.title })}
                checked={p.apps.includes(app.id)}
                onChange={(on) => void attempt(() => setApp(p.id, app.id, on).finally(q.reload))}
              />
            ))}
            <OpenRow label={t("people.invite.title")} href={INVITE} />
          </Group>
        ) : (
          <NoRows>{t("people.app.gone")}</NoRows>
        )
      }
    </Loaded>
  )
}
