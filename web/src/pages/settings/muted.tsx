import { inboxMutesList, inboxUnmute } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Act, Group, NoRows, Row } from "./quiet"

export function MutedSenders() {
  const mutes = useQuery("inbox-mutes", () => inboxMutesList())
  return (
    <Group title={t("inbox.prefs.muted.title")} description={t("inbox.prefs.muted.hint")}>
      <Loaded q={mutes}>
        {(list) =>
          list.length === 0 ? (
            <NoRows>{t("inbox.prefs.muted.none")}</NoRows>
          ) : (
            list.map((m) => (
              <Row
                key={m.senderKey}
                label={<bdi>{m.sender || m.senderKey}</bdi>}
                hint={t("inbox.prefs.since", { date: shortDate(m.createdAt) })}
              >
                <Act
                  aria-label={t("inbox.prefs.unmuteName", { name: m.sender || m.senderKey })}
                  onClick={() => void attempt(() => inboxUnmute({ key: m.senderKey }).then(mutes.reload))}
                >
                  {t("inbox.prefs.unmute")}
                </Act>
              </Row>
            ))
          )
        }
      </Loaded>
    </Group>
  )
}
