import { Field, Input, RadioGroup, RadioGroupItem, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { t } from "../../i18n"
import { shortDate } from "../../lib/format"
import { OnlyHere } from "./bits"
import { goodPath, LIVES, withKind, type LinkDraft } from "./shared-model"

export function LinkForm({
  draft,
  host,
  taken,
  now,
  onChange,
}: {
  draft: LinkDraft
  host: string
  taken: boolean
  now: number
  onChange: (next: LinkDraft) => void
}) {
  const error = taken
    ? t("pages.shared.form.pathTaken")
    : goodPath(draft.path)
      ? undefined
      : t("pages.shared.form.pathBad")
  return (
    <div className="grid min-w-0 gap-7">
      <OnlyHere host={host} />
      <RadioGroup
        variant="row"
        aria-label={t("pages.shared.form.who")}
        value={draft.kind}
        onValueChange={(v) => onChange(withKind(draft, v === "readable" ? "readable" : "secret"))}
        className="border-y border-border [&_[data-slot=radio-group-item]]:min-h-16 [&_[data-slot=radio-group-item]]:px-2 [&_[data-slot=radio-group-item]>span>span]:whitespace-normal [&_[data-state=unchecked]_[data-slot=radio-group-indicator]]:inset-ring-muted-foreground"
      >
        <RadioGroupItem
          value="secret"
          label={t("pages.shared.link.secret")}
          description={t("pages.shared.form.secret")}
        />
        <RadioGroupItem
          value="readable"
          label={t("pages.shared.link.readable")}
          description={t("pages.shared.form.readable")}
        />
      </RadioGroup>
      {draft.kind === "readable" && (
        <Field label={t("pages.shared.form.path")} error={error}>
          <Input
            start={
              <span className="max-w-40 truncate text-sm md:max-w-72" dir="ltr">
                {host}/
              </span>
            }
            dir="ltr"
            autoComplete="off"
            spellCheck={false}
            maxLength={48}
            className="max-md:min-h-11"
            value={draft.path}
            onChange={(e) => onChange({ ...draft, path: e.target.value })}
          />
        </Field>
      )}
      <Field
        label={t("pages.shared.form.life")}
        description={
          draft.days > 0
            ? t("pages.shared.form.until", { date: shortDate(now / 1000 + draft.days * 86_400) })
            : t("pages.shared.form.untilStopped")
        }
      >
        <SegmentedControl
          value={String(draft.days)}
          onValueChange={(days) => days && onChange({ ...draft, days: Number(days) })}
          className="mt-1.5 max-md:flex max-md:w-full [&_[data-slot=segmented-control-item]]:min-h-7.5 [&_[data-slot=segmented-control-item]]:px-4 max-md:[&_[data-slot=segmented-control-item]]:min-h-11 max-md:[&_[data-slot=segmented-control-item]]:flex-1 max-md:[&_[data-slot=segmented-control-item]]:px-1"
        >
          {LIVES.map((days) => (
            <SegmentedControlItem key={days} value={String(days)}>
              {days === 0 ? t("pages.shared.form.forever") : t("pages.shared.form.days", { count: days })}
            </SegmentedControlItem>
          ))}
        </SegmentedControl>
      </Field>
    </div>
  )
}
