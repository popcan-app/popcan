import { t } from "../i18n"
import type { AgreementText } from "./agreements-model"

export function AgreementWords({ text }: { text: AgreementText }) {
  return (
    <dl className="grid min-w-0 gap-2 text-sm">
      {(["does", "sends", "note"] as const).map((part) => (
        <div key={part} className="min-w-0">
          <dt className="font-medium">{t(`agreements.part.${part}`)}</dt>
          <dd className="text-muted-foreground">{t(text[part])}</dd>
        </div>
      ))}
    </dl>
  )
}
