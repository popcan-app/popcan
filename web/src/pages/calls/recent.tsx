import { LoadError, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { useState } from "react"
import { callsOverview, numbersOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { voiceLines } from "./calls-model"
import { History } from "./history"
import { Messages } from "./messages"
import { CALLS_PATH } from "./paths"
import { callsTabs } from "./tabs"

export function Recent({ talk }: { talk?: string }) {
  const [calling, setCalling] = useState(false)
  const ov = useQuery("numbers:overview", () => numbersOverview(), 60_000)
  const calls = useQuery("calls:overview", () => callsOverview(), 30_000)
  const data = ov.data
  const voice = voiceLines(calls.data?.routes ?? [])
  const reload = () => {
    ov.reload()
    calls.reload()
  }
  const showCalls = calling && talk === undefined
  const tools = (
    <SegmentedControl
      aria-label={t("inbox.calls.recent.view")}
      value={showCalls ? "calls" : "messages"}
      onValueChange={(v) => {
        setCalling(v === "calls")
        if (v === "calls") navigate(CALLS_PATH)
      }}
    >
      <SegmentedControlItem value="messages">{t("inbox.calls.tabs.messages")}</SegmentedControlItem>
      <SegmentedControlItem value="calls">{t("inbox.calls.tabs.calls")}</SegmentedControlItem>
    </SegmentedControl>
  )
  return (
    <PageShell section="calls" pageKey="recent" tabs={callsTabs("recent")}>
      {ov.error && !data ? <LoadError {...kitProps.loadError} onRetry={ov.reload} /> : null}
      {data && showCalls ? (
        <History lines={data.lines} voice={voice} missed={calls.data?.missed ?? 0} tools={tools} onChanged={reload} />
      ) : null}
      {data && !showCalls ? (
        <Messages overview={data} voice={voice} talk={talk} tools={tools} onChanged={reload} />
      ) : null}
    </PageShell>
  )
}
