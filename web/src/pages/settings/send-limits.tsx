import { Button, Callout, Field, Input, SettingsRow } from "@popcan/ui"
import { Hand } from "lucide-react"
import type { AskLimit, SendUsage } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate, useLocation } from "../../lib/router"
import {
  CHANNELS,
  limitPath,
  limitsPath,
  parseSendLimit,
  PERIODS,
  stoppedText,
  usedText,
  type LimitsDraft,
} from "./send-limits-model"

const handIcon = <Hand />

/** Why a message waits for the owner, and the way to the limit that stopped it. */
export function LimitNote({ limit }: { limit: AskLimit }) {
  const path = limitPath(limit)
  const here = useLocation() === path
  return (
    <Callout tone="info" icon={handIcon} title={stoppedText(limit)}>
      <div className="grid justify-items-start gap-2">
        <span>{t("approvals.send.once")}</span>
        {!here && (
          <Button size="sm" onClick={() => navigate(path)}>
            {t("approvals.send.change")}
          </Button>
        )}
      </div>
    </Callout>
  )
}

/** The way to the answers about agents from where mail and SMS are set up. */
export function PolicyLink() {
  return (
    <SettingsRow label={t("approvals.link.label")} description={t("approvals.link.description")}>
      <Button size="sm" onClick={() => navigate(limitsPath)}>
        {t("common.action.open")}
      </Button>
    </SettingsRow>
  )
}

export function LimitFields({
  draft,
  usage,
  onChange,
}: {
  draft: LimitsDraft
  usage: SendUsage | undefined
  onChange: (draft: LimitsDraft) => void
}) {
  return (
    <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(11rem,100%),1fr))] gap-x-4.5 gap-y-3">
      {CHANNELS.flatMap((channel) =>
        PERIODS.map((period) => {
          const text = draft[channel][period]
          return (
            <Field
              key={`${channel}:${period}`}
              label={t(`approvals.send.${channel}.${period}`)}
              description={usedText(usage?.[channel][period], period)}
              error={parseSendLimit(text) === undefined ? t("approvals.send.error") : undefined}
            >
              <Input
                inputMode="numeric"
                autoComplete="off"
                maxLength={7}
                placeholder={t("approvals.send.none")}
                value={text}
                onChange={(e) => onChange({ ...draft, [channel]: { ...draft[channel], [period]: e.target.value } })}
              />
            </Field>
          )
        }),
      )}
    </div>
  )
}
