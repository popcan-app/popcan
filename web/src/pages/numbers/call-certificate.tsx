import { Button, CopyButton, Dialog, DialogContent } from "@popcan/ui"
import { useState } from "react"
import { callsTrunksCertificate, type SipTrunk } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { fingerprintText } from "../calls/calls-model"

/** What is wrong with an account's certificate, and the way to accept it. */
export function TrunkCertificate({ trunk, onChanged }: { trunk: SipTrunk; onChanged: () => void }) {
  const [open, setOpen] = useState(false)
  const shown = trunk.state === "failed" && trunk.error === "certificate" ? trunk.certificate : undefined
  if (!shown)
    return trunk.accepted ? (
      <p className="text-xs text-muted-foreground">{t("callsp.trunk.certificate.accepted")}</p>
    ) : null
  return (
    <>
      <Button className="justify-self-start" onClick={() => setOpen(true)}>
        {t("callsp.trunk.certificate.review")}
      </Button>
      {open && (
        <Dialog open onOpenChange={setOpen}>
          <DialogContent
            {...kitProps.dialogContent}
            title={t("callsp.trunk.certificate.title", { server: trunk.host })}
            footer={
              <>
                <Button onClick={() => setOpen(false)}>{t("common.action.cancel")}</Button>
                <Button
                  variant="danger"
                  onClick={() => {
                    setOpen(false)
                    void attempt(async () => {
                      await callsTrunksCertificate({ id: trunk.id }, { fingerprint: shown })
                      onChanged()
                    })
                  }}
                >
                  {t("callsp.trunk.certificate.accept")}
                </Button>
              </>
            }
          >
            <CertificateText shown={shown} changed={Boolean(trunk.accepted)} />
          </DialogContent>
        </Dialog>
      )}
    </>
  )
}

export function CertificateText({ shown, changed }: { shown: string; changed: boolean }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="grid min-w-0 gap-3 text-sm">
      {changed && <p className="text-danger">{t("callsp.trunk.certificate.changed")}</p>}
      <p>{t("callsp.trunk.certificate.compare")}</p>
      <div className="grid min-w-0 gap-1">
        <p className="text-label text-muted-foreground">{t("callsp.trunk.certificate.fingerprint")}</p>
        <div className="flex min-w-0 items-start gap-2">
          <code dir="ltr" className="min-w-0 flex-1 font-mono text-sm break-all select-all">
            {fingerprintText(shown)}
          </code>
          <CopyButton
            {...kitProps.copyButton}
            copied={copied}
            copyLabel={t("common.action.copy")}
            onClick={() => copy(fingerprintText(shown), () => setCopied(true))}
          />
        </div>
      </div>
    </div>
  )
}
