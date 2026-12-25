import { Button, Checkbox, Field } from "@popcan/ui"
import { useState } from "react"
import { agreementsDecide, type AgreementConsentView } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { decideError } from "../agreements-model"
import { touch } from "./parts"

/** The words of the consent by the id the server names. A changed meaning is a new id, never a new wording here. */
const TEXTS: Readonly<Record<string, { title: MessageKey; text: MessageKey; accept: MessageKey }>> = {
  stashV1: { title: "stash.consentV1.title", text: "stash.consentV1.text", accept: "agreements.stashV1.statement" },
}

export function StashConsent({
  view,
  onAgreed,
  onWhy,
}: {
  view: AgreementConsentView
  onAgreed: () => void
  onWhy: () => void
}) {
  const [tick, setTick] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const words = Object.hasOwn(TEXTS, view.text) ? TEXTS[view.text] : undefined
  const agree = () => {
    setBusy(true)
    setError(undefined)
    agreementsDecide({ consents: [{ id: "stash", version: view.version }] })
      .then(onAgreed)
      .catch((e: unknown) => {
        setError(decideError(e))
        setBusy(false)
      })
  }
  return (
    <div className={`${touch} h-full min-h-0 min-w-0 overflow-y-auto`}>
      <div className="mx-auto grid w-full max-w-140 min-w-0 content-start gap-6 px-6 pt-24 pb-14 max-md:px-4 max-md:pt-10">
        {words ? (
          <>
            <h2 className="text-3xl leading-tight font-medium tracking-tight text-balance">{t(words.title)}</h2>
            <p className="text-md leading-relaxed text-pretty">{t(words.text)}</p>
            <Field layout="choice" label={t(words.accept)} className="max-md:min-h-11">
              <Checkbox checked={tick} onCheckedChange={(on) => setTick(on === true)} />
            </Field>
            <ErrorLine text={error} />
            <div className="flex flex-wrap gap-2">
              <Button
                variant="neutral"
                size="lg"
                className="max-md:w-full"
                disabled={!tick}
                loading={busy}
                onClick={agree}
              >
                {t("stash.consent.open")}
              </Button>
              <Button variant="ghost" size="lg" className="max-md:w-full" onClick={onWhy}>
                {t("stash.consent.why")}
              </Button>
            </div>
          </>
        ) : (
          <>
            <h2 className="text-3xl leading-tight font-medium tracking-tight">{t("stash.consent.old")}</h2>
            <Button variant="neutral" size="lg" className="justify-self-start" onClick={() => window.location.reload()}>
              {t("app.pageFailed.reload")}
            </Button>
          </>
        )}
      </div>
    </div>
  )
}
