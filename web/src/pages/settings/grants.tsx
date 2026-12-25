import { inboxGrantRevoke, inboxGrantsList } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Act, Group, NoRows, Row } from "./quiet"

export function Grants() {
  const grants = useQuery("inbox-grants", () => inboxGrantsList())
  return (
    <Group title={t("inbox.prefs.always.title")} description={t("inbox.prefs.always.hint")}>
      <Loaded q={grants}>
        {(list) =>
          list.length === 0 ? (
            <NoRows>{t("inbox.prefs.always.none")}</NoRows>
          ) : (
            list.map((g) => (
              <Row key={g.key} label={<bdi>{g.title}</bdi>} hint={<bdi>{g.sender}</bdi>}>
                <Act
                  aria-label={t("inbox.prefs.revokeOf", { name: g.title })}
                  onClick={() => void attempt(() => inboxGrantRevoke({ key: g.key }).then(grants.reload))}
                >
                  {t("inbox.prefs.revoke")}
                </Act>
              </Row>
            ))
          )
        }
      </Loaded>
    </Group>
  )
}
