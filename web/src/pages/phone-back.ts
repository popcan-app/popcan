import { t } from "../i18n"
import { navigate } from "../lib/router"
import { PHONE_PATH } from "./phone-view"

/** The way back from a page that is a part of the phone's setup. */
export const toPhone = { backLabel: t("apps.phone.toPhone"), onBack: () => navigate(PHONE_PATH) }
