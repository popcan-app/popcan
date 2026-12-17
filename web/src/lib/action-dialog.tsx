import { ActionForm, Dialog, DialogContent, type ActionOutput } from "@popcan/ui"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import type { WidgetTarget } from "../pages/home-model"

/** Asks for the fields of a button before it runs. */
export function ActionDialog({
  target,
  onClose,
  onRun,
}: {
  target: WidgetTarget | undefined
  onClose: () => void
  onRun: (params: ActionOutput) => void
}) {
  return (
    <Dialog
      open={target !== undefined}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      {target && (
        <DialogContent
          {...kitProps.dialogContent}
          title={target.label}
          description={target.skill && t("home.tap.goesTo", { skill: target.skill })}
          showClose
        >
          <ActionForm
            {...kitProps.actionForm}
            fields={target.fields}
            onSubmit={(output) => {
              onClose()
              onRun(output)
            }}
            onCancel={onClose}
          />
        </DialogContent>
      )}
    </Dialog>
  )
}
