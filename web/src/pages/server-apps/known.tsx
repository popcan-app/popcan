import type { ServerAppKnown } from "../../api/api.gen"
import { t } from "../../i18n"
import { Notice } from "./bits"

/** An app that everybody who read about it could sign in to. */
export const KnownPassword = ({ known: { login, password } }: { known: ServerAppKnown }) => (
  <Notice title={t("serverapps.known.title")}>
    <p>
      {login ? t("serverapps.known.both", { login, password }) : t("serverapps.known.password", { password })}{" "}
      {t("serverapps.known.text")}
    </p>
  </Notice>
)
