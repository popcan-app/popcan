import { Button, Dialog, DialogContent, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { skillsSave } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { skillError, template, validSlug } from "./skills-model"

export function NewSkillDialog({
  open,
  onOpenChange,
  taken,
  onCreated,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  taken: readonly string[]
  onCreated: (slug: string) => void
}) {
  const [slug, setSlug] = useState("")
  const [error, setError] = useState<string>()
  const ok = validSlug(slug, taken)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("skillsp.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!ok) return
            skillsSave({ slug }, { files: template(slug), message: t("skillsp.new.message") })
              .then(() => {
                setSlug("")
                setError(undefined)
                onOpenChange(false)
                onCreated(slug)
              })
              .catch((err: unknown) => setError(skillError(err)))
          }}
        >
          <Field label={t("skillsp.new.slug")} description={t("skillsp.new.slugHint")} error={error}>
            <Input
              value={slug}
              maxLength={40}
              autoComplete="off"
              onChange={(e) => setSlug(e.target.value.toLowerCase())}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={!ok}>
              {t("tasks.new.create")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
