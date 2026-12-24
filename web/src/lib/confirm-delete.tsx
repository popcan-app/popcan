import { InlineConfirm } from "@popcan/ui"
import { Trash2 } from "lucide-react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"

/** The question before something is deleted for good. Give it the thing's id as key, so an open question never moves to another. */
export function ConfirmDelete({
  question,
  label = t("common.action.delete"),
  icon = false,
  disabled,
  onConfirm,
}: {
  question: string
  label?: string
  icon?: boolean
  disabled?: boolean
  onConfirm: () => void
}) {
  return (
    <InlineConfirm
      {...kitProps.inlineConfirm}
      label={label}
      question={question}
      confirmLabel={t("common.action.delete")}
      icon={icon ? <Trash2 aria-hidden /> : undefined}
      disabled={disabled}
      onConfirm={onConfirm}
    />
  )
}
