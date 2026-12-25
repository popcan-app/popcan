import { SegmentedControl, SegmentedControlItem } from "@popcan/ui"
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

/** The same tabs in a row of their own under the header, for a narrow screen. */
export function CallsTabsRow({ value }: { value: CallsTab }) {
  const tabs = callsTabs(value)
  return (
    <SegmentedControl
      aria-label={tabs.label}
      value={value}
      onValueChange={tabs.onChange}
      className="w-full [&>*]:min-h-11 [&>*]:flex-1"
    >
      {tabs.items.map(({ id, label }) => (
        <SegmentedControlItem key={id} value={id}>
          {label}
        </SegmentedControlItem>
      ))}
    </SegmentedControl>
  )
}
