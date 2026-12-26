import { useMemo } from "react"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import type { BodyProps } from "../settings/body"
import { useHead } from "../settings/head"
import { Act, Group, NoRows, OpenRow } from "../settings/quiet"
import { NoAddress } from "./bits"
import { useHousehold } from "./data"
import { mayLine, stateLine, whoMay } from "./model"
import { appPeoplePath, INVITE, personPath } from "./paths"

/** The people the owner lets into server apps. */
export function People({ s, now }: BodyProps) {
  const q = useHousehold()
  useHead(
    useMemo(
      () => ({
        description: t("people.about"),
        aside: (
          <Act variant="neutral" className="justify-self-start" onClick={() => navigate(INVITE)}>
            {t("people.invite.title")}
          </Act>
        ),
      }),
      [],
    ),
  )
  return (
    <>
      <NoAddress s={s} />
      <Loaded q={q}>
        {({ people, apps }) => (
          <>
            <Group title={t("people.list.title")}>
              {people.length === 0 ? <NoRows>{t("people.empty")}</NoRows> : null}
              {people.map((p) => (
                <OpenRow
                  key={p.id}
                  label={p.name}
                  hint={
                    <>
                      <span className="block">{stateLine(p, now)}</span>
                      <span className="block">{mayLine(p, apps)}</span>
                    </>
                  }
                  href={personPath(p.id)}
                />
              ))}
            </Group>
            {people.length > 0 && apps.length > 0 ? (
              <Group title={t("people.apps.title")}>
                {apps.map((a) => (
                  <OpenRow key={a.id} label={a.title} hint={whoMay(a.id, people)} href={appPeoplePath(a.id)} />
                ))}
              </Group>
            ) : null}
          </>
        )}
      </Loaded>
    </>
  )
}
