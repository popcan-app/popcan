import type { MessageKey } from "../../i18n"
import type { SettingsPageId } from "./map"

/** A setting the search finds by its own name, and by other words when they are given. */
export interface SearchRow {
  page: SettingsPageId
  label: MessageKey
  words?: MessageKey
}
