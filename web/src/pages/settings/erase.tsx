import { Button, Dialog, DialogContent, Field, Input, SettingsGroup, SettingsRow } from "@popcan/ui"
import { useState } from "react"
import { systemReset, tunnelGet } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"

export function Erase() {
  const [open, setOpen] = useState(false)
  const [word, setWord] = useState("")
  const tunnel = useQuery("tunnel", () => tunnelGet()).data?.panel || undefined
  return (
    <>
      <SettingsGroup title={t("settings.danger.zone.title")} tone="danger">
        <SettingsRow
          label={t("settings.danger.reset.label")}
          description={t("settings.panel.danger.reset.description")}
        >
          <Button size="sm" variant="danger" onClick={() => setOpen(true)}>
            {t("settings.danger.reset.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent {...kitProps.dialogContent} title={t("settings.danger.reset.label")}>
          <p className="text-sm text-muted-foreground">{t("settings.panel.danger.reset.warning")}</p>
          {tunnel && (
            <div className="grid justify-items-start gap-2">
              <p role="status" className="text-sm text-danger">
                {t("settings.panel.danger.reset.tunnel", { panel: tunnel })}
              </p>
              <Button size="sm" onClick={() => navigate("/settings/address")}>
                {t("settings.panel.danger.reset.tunnelOpen")}
              </Button>
            </div>
          )}
          <Field label={t("settings.panel.danger.reset.type")}>
            <Input value={word} onChange={(e) => setWord(e.currentTarget.value)} autoComplete="off" />
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setOpen(false)}>{t("common.action.cancel")}</Button>
            <Button
              variant="danger"
              disabled={word !== "reset" || tunnel !== undefined}
              onClick={() =>
                void attempt(async () => {
                  await systemReset({ confirm: word })
                  window.location.assign("/")
                })
              }
            >
              {t("settings.danger.reset.label")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}
