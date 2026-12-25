import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { CALLS_PATH, NUMBERS_PATH } from "./paths"

export type CallsTab = "recent" | "numbers"

/** The two tabs in the header of Calls and messages. */
export const callsTabs = (value: CallsTab) => ({
  label: t("inbox.calls.tabs.label"),
  value,
  onChange: (id: string) => navigate(id === "numbers" ? NUMBERS_PATH : CALLS_PATH),
  items: [
    { id: "recent", label: t("inbox.calls.tabs.recent") },
    { id: "numbers", label: t("inbox.calls.tabs.numbers") },
  ],
})
