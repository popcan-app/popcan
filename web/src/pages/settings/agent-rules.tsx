import { Field, Textarea } from "@popcan/ui"
import { useId, useState } from "react"
import { settingsPut, settingsReset, type AgentStatus, type Setting } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { ConfirmDelete } from "../../lib/confirm-delete"
import { ruleCount } from "../agent-model"
import { Dlg, DlgActions } from "./quiet"

/** What every agent is told first: Popcan's own rules to read, and the owner's to write. */
export function PromptRules({
  setting,
  status,
  form,
  onSaved,
}: {
  setting: Setting | undefined
  status: AgentStatus | undefined
  form?: string
  onSaved: () => void
}) {
  const saved = setting?.value ?? ""
  const [draft, setDraft] = useState<string | null>(null)
  const { error, act } = useAct(() => undefined)
  const rules = draft ?? saved
  return (
    <>
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          act("save", () => settingsPut({ key: "agent.rules" }, { value: rules }).then(onSaved))
        }}
      >
        <Field
          label={t("agent.rules.yours.title")}
          description={t("agent.rules.yours.count", { count: ruleCount(rules) })}
        >
          <Textarea
            rows={5}
            dir="auto"
            spellCheck
            maxLength={4000}
            disabled={!setting}
            value={rules}
            onChange={(e) => setDraft(e.target.value)}
          />
        </Field>
      </form>
      <ErrorLine text={error} />
      <div>
        <ConfirmDelete
          label={t("agent.rules.yours.reset")}
          question={t("agent.rules.yours.resetQuestion")}
          disabled={!setting || (!rules && !saved)}
          onConfirm={() => act("reset", () => settingsReset({ key: "agent.rules" }).then(onSaved))}
        />
      </div>
      {status?.popcanRules && (
        <details className="min-w-0 border-t border-border pt-3 text-sm">
          <summary className="cursor-pointer font-medium max-md:py-2">{t("agent.rules.popcan.title")}</summary>
          <p className="pt-1 text-xs text-muted-foreground">{t("agent.rules.popcan.subtitle")}</p>
          <pre
            dir="auto"
            className="pt-2 font-sans text-xs leading-relaxed whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere] select-text"
          >
            {status.popcanRules}
          </pre>
        </details>
      )}
    </>
  )
}

export function RulesDialog({
  setting,
  status,
  onClose,
  onSaved,
}: {
  setting: Setting | undefined
  status: AgentStatus | undefined
  onClose: () => void
  onSaved: () => void
}) {
  const form = useId()
  return (
    <Dlg
      onClose={onClose}
      title={t("agent.rules.title")}
      description={t("agent.rules.yours.subtitle")}
      footer={<DlgActions onCancel={onClose} form={form} label={t("common.action.save")} disabled={!setting} />}
    >
      <PromptRules
        setting={setting}
        status={status}
        form={form}
        onSaved={() => {
          onSaved()
          onClose()
        }}
      />
    </Dlg>
  )
}
