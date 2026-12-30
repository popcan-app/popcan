import { Button } from "@popcan/ui"
import { useMemo, useState } from "react"
import { linkStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { LinkIdentity } from "./link-id"
import { Dlg, Group, OpenRow, Row } from "./quiet"
import { Statistics } from "./statistics"

const RECEIVES = ["news", "achievements", "statistics", "off"] as const

/** What the server exchanges with popcan.app, the switch of the statistics and the ID of this server. */
export function PopcanLink({ now }: Pick<BodyProps, "now">) {
  useHead(useMemo(() => ({ description: t("settings.panel.link.intro") }), []))
  const status = useQuery("link-status-settings", () => linkStatus(), 60_000).data
  const [open, setOpen] = useState(false)
  const close = () => setOpen(false)
  return (
    <>
      <Group title={t("settings.panel.link.title")}>
        {status && !status.enabled && (
          <Row label={t("settings.panel.link.state.offLabel")} hint={t("settings.panel.link.state.offHint")} />
        )}
        <OpenRow
          label={t("settings.panel.link.receives.title")}
          hint={t("settings.panel.link.receives.hint")}
          onOpen={() => setOpen(true)}
        />
      </Group>
      <Statistics now={now} />
      <LinkIdentity />
      <Dlg
        open={open}
        onClose={close}
        title={t("settings.panel.link.receives.title")}
        description={t("settings.panel.link.receives.hint")}
        footer={
          <Button variant="neutral" onClick={close}>
            {t("common.action.done")}
          </Button>
        }
      >
        <dl className="grid gap-4 text-sm">
          {RECEIVES.map((x) => (
            <div key={x} className="grid gap-1">
              <dt className="font-medium">{t(`settings.panel.link.receives.${x}.title`)}</dt>
              <dd className="text-pretty text-muted-foreground">{t(`settings.panel.link.receives.${x}.text`)}</dd>
            </div>
          ))}
        </dl>
      </Dlg>
    </>
  )
}
