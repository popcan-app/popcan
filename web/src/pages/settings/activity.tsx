import { Button, Dialog, DialogContent, SettingsGroup, SettingsNote, SettingsRow, Tag } from "@popcan/ui"
import { Download, History, Shield } from "lucide-react"
import { useState } from "react"
import { auditList, tokensList, type AuditEntry } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { dateTime } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { Mono } from "./parts"
import { actorOf } from "./model"

function AuditDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const tokens = useQuery("settings-tokens", () => tokensList())
  const [before, setBefore] = useState(0)
  const page = useQuery(`settings-audit-${before}`, () => auditList({ before, limit: 50 }))
  const [seen, setSeen] = useState<AuditEntry[]>([])
  const shown = [...seen, ...(page.data?.entries ?? [])]
  const last = page.data?.entries.at(-1)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("settings.privacy.audit.title")}>
        <ul className="grid max-h-[60dvh] min-w-0 gap-1 overflow-y-auto">
          {shown.map((e) => {
            const who = actorOf(e.actor, tokens.data ?? [])
            return (
              <li key={e.id} className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-baseline gap-2 text-sm">
                <span className="text-xs text-muted-foreground tabular-nums">{dateTime(e.at)}</span>
                <span className="min-w-0 truncate">
                  <bdi>{who.kind === "owner" ? t("settings.panel.audit.you") : who.name}</bdi> · <Mono>{e.action}</Mono>
                  {e.target ? (
                    <>
                      {" "}
                      <Mono>{e.target}</Mono>
                    </>
                  ) : null}
                </span>
                <Tag size="sm" tone={(e.status ?? 0) >= 400 ? "danger" : "ok"} className="tabular-nums">
                  {e.status ?? ""}
                </Tag>
              </li>
            )
          })}
          {page.data && shown.length === 0 ? (
            <li className="text-sm text-muted-foreground">{t("settings.panel.audit.empty")}</li>
          ) : null}
        </ul>
        <div className="flex justify-end gap-2">
          {last && page.data && page.data.entries.length === 50 ? (
            <Button
              onClick={() => {
                setSeen(shown)
                setBefore(last.id)
              }}
            >
              {t("settings.panel.audit.more")}
            </Button>
          ) : null}
          <Button onClick={() => onOpenChange(false)}>{t("common.action.close")}</Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function Activity() {
  const summary = useQuery("settings-audit-summary", () => auditList({ limit: 1 }))
  const [open, setOpen] = useState(false)
  return (
    <>
      <SettingsNote icon={<Shield />}>{t("settings.privacy.note")}</SettingsNote>
      <SettingsGroup title={t("settings.privacy.audit.title")}>
        <SettingsRow
          icon={<History />}
          iconTone="agent"
          label={t("settings.privacy.audit.label")}
          description={
            summary.data ? (
              <span className="tabular-nums">
                {t("settings.privacy.audit.description", {
                  count: summary.data.total,
                  period: t("settings.option.year", { count: 1 }),
                })}
              </span>
            ) : undefined
          }
        >
          <Button size="sm" onClick={() => setOpen(true)}>
            {t("settings.privacy.audit.open")}
          </Button>
        </SettingsRow>
        <SettingsRow label={t("settings.privacy.export.label")} description={t("settings.privacy.export.description")}>
          <Button size="sm" onClick={() => void attempt(() => download("/api/v1/audit/export", "popcan-audit.jsonl"))}>
            <Download aria-hidden />
            {t("settings.privacy.export.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      {open ? <AuditDialog open={open} onOpenChange={setOpen} /> : null}
    </>
  )
}
