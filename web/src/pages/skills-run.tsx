import {
  Button,
  Dialog,
  DialogContent,
  Field,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Textarea,
} from "@popcan/ui"
import { Play } from "lucide-react"
import { useState } from "react"
import { runsStart, type Skill, type SkillRun } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, useAct } from "../lib/act"
import { useHeld } from "../lib/held"
import { useNarrow } from "../lib/use-narrow"
import { skillError } from "./skills-model"
import { heldFunctions, heldParams } from "./skills-store"
import { parseParams } from "./tasks-model"

const nothing = () => {}

export function runnable(skill: Pick<Skill, "functions">): string[] {
  return skill.functions.filter((f) => !f.view).map((f) => f.name)
}

export function RunBox({
  skill,
  unsaved,
  onStarted,
}: {
  skill: Skill
  unsaved: boolean
  onStarted: (run: SkillRun) => void
}) {
  const functions = runnable(skill)
  const picked = useHeld(heldFunctions)[skill.slug] ?? ""
  const fn = functions.includes(picked) ? picked : (functions[0] ?? "")
  const key = `${skill.slug}#${fn}`
  const params = useHeld(heldParams)[key] ?? "{}"
  const { busy, error, act } = useAct(nothing)
  const parsed = parseParams(params)
  return (
    <div className="grid min-w-0 gap-2">
      <Select value={fn} onValueChange={(name) => heldFunctions.change((all) => ({ ...all, [skill.slug]: name }))}>
        <SelectTrigger aria-label={t("skillsp.function")} />
        <SelectContent>
          {functions.map((name) => (
            <SelectItem key={name} value={name}>
              <span className="font-mono">{name}</span>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Field label={t("tasks.script.parameters")} error={parsed.ok ? undefined : t("tasks.edit.badParams")}>
        <Textarea
          className="font-mono"
          rows={3}
          maxLength={8000}
          value={params}
          onChange={(e) => {
            const text = e.target.value
            heldParams.change((all) => ({ ...all, [key]: text }))
          }}
        />
      </Field>
      {unsaved && <p className="text-xs text-warn">{t("skillsp.runs.unsaved")}</p>}
      <Button
        variant="primary"
        loading={busy !== undefined}
        disabled={!fn || !parsed.ok || busy !== undefined}
        onClick={() => {
          if (!parsed.ok) return
          const value = parsed.value ?? {}
          act("run", () =>
            runsStart({ slug: skill.slug, fn }, { params: value }).then(onStarted, (err: unknown) => {
              throw new Error(skillError(err), { cause: err })
            }),
          )
        }}
      >
        <Play aria-hidden />
        {t("skillsp.run")}
      </Button>
      <ErrorLine text={error} />
    </div>
  )
}

export function RunButton({
  skill,
  unsaved,
  onStarted,
}: {
  skill: Skill
  unsaved: boolean
  onStarted: (run: SkillRun) => void
}) {
  const [open, setOpen] = useState(false)
  const narrow = useNarrow()
  if (runnable(skill).length === 0) return null
  const box = (
    <RunBox
      skill={skill}
      unsaved={unsaved}
      onStarted={(run) => {
        setOpen(false)
        onStarted(run)
      }}
    />
  )
  if (narrow)
    return (
      <>
        <Button variant="neutral" onClick={() => setOpen(true)}>
          <Play aria-hidden />
          {t("skillsp.runTitle")}
        </Button>
        {open && (
          <Dialog open onOpenChange={setOpen}>
            <DialogContent {...kitProps.dialogContent} title={t("skillsp.runTitle")} showClose>
              {box}
            </DialogContent>
          </Dialog>
        )}
      </>
    )
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button size="sm" variant="neutral">
          <Play aria-hidden />
          {t("skillsp.runTitle")}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" aria-label={t("skillsp.runTitle")}>
        {box}
      </PopoverContent>
    </Popover>
  )
}
