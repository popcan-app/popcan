import { Check, CircleAlert, Copy, Printer } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Checkbox } from "../checkbox"
import { Field } from "../field"
import { isPhraseLength, phraseItems, phraseWordCount } from "./auth"

export interface RecoveryPhraseGridProps extends Omit<ComponentProps<"div">, "onCopy" | "children"> {
  words: readonly string[]
  wordCount?: number
  onCopy?: () => void
  copied?: boolean
  onPrint?: () => void
  saved?: boolean
  onSavedChange?: (saved: boolean) => void
  label?: string
  copyLabel?: string
  copiedLabel?: string
  printLabel?: string
  savedLabel?: string
  savedDescription?: string
  invalidLabel?: string
}

export interface RecoveryPhraseGridLabels {
  label: string
  copyLabel: string
  copiedLabel: string
  printLabel: string
  savedLabel: string
  invalidLabel: string
}

export const recoveryPhraseGridLabels: RecoveryPhraseGridLabels = {
  label: "Recovery phrase",
  copyLabel: "Copy",
  copiedLabel: "Copied",
  printLabel: "Print",
  savedLabel: "I saved these words somewhere safe",
  invalidLabel: "A recovery phrase has 12 words",
}

function RecoveryPhraseGrid({
  words,
  wordCount = phraseWordCount,
  onCopy,
  copied = false,
  onPrint,
  saved,
  onSavedChange,
  label = recoveryPhraseGridLabels.label,
  copyLabel = recoveryPhraseGridLabels.copyLabel,
  copiedLabel = recoveryPhraseGridLabels.copiedLabel,
  printLabel = recoveryPhraseGridLabels.printLabel,
  savedLabel = recoveryPhraseGridLabels.savedLabel,
  savedDescription,
  invalidLabel = recoveryPhraseGridLabels.invalidLabel,
  className,
  ...props
}: RecoveryPhraseGridProps) {
  const labelId = useId()
  const items = phraseItems(words)
  const valid = isPhraseLength(words.length, wordCount)
  return (
    <div
      data-slot="recovery-phrase-grid"
      data-count={items.length}
      data-valid={valid}
      className={cn("grid min-w-0 gap-3", className)}
      {...props}
    >
      <p id={labelId} className="sr-only">
        {label}
      </p>
      <ol
        role="list"
        aria-labelledby={labelId}
        translate="no"
        data-slot="recovery-phrase-words"
        className="grid min-w-0 grid-cols-2 gap-1.5 rounded-xl bg-surface-2 p-2 sm:grid-cols-3"
      >
        {items.map((item) => (
          <li
            key={item.number}
            data-slot="recovery-phrase-word"
            className="flex min-h-8 min-w-0 items-baseline gap-2 rounded-md bg-surface px-2 py-1.5 shadow-raise"
          >
            <span className="w-5 shrink-0 text-end text-xs text-muted-foreground tabular-nums">{item.number}.</span>
            <span dir="ltr" className="min-w-0 font-mono text-sm font-medium [overflow-wrap:anywhere]">
              {item.word}
            </span>
          </li>
        ))}
      </ol>
      {!valid && (
        <p
          data-slot="recovery-phrase-invalid"
          className="flex min-w-0 items-start gap-1.5 text-xs text-danger [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0"
        >
          <CircleAlert aria-hidden />
          <span className="min-w-0">{invalidLabel}</span>
        </p>
      )}
      {(onCopy || onPrint) && (
        <div data-slot="recovery-phrase-actions" className="flex min-w-0 flex-wrap gap-2">
          {onCopy && (
            <Button size="sm" data-state={copied ? "copied" : "idle"} onClick={onCopy}>
              {copied ? <Check aria-hidden className="text-ok" /> : <Copy aria-hidden />}
              <span className="truncate">{copied ? copiedLabel : copyLabel}</span>
            </Button>
          )}
          {onPrint && (
            <Button size="sm" onClick={onPrint}>
              <Printer aria-hidden />
              <span className="truncate">{printLabel}</span>
            </Button>
          )}
          <span role="status" className="sr-only">
            {copied ? copiedLabel : ""}
          </span>
        </div>
      )}
      {onSavedChange && (
        <Field layout="choice" label={savedLabel} description={savedDescription}>
          <Checkbox checked={saved ?? false} onCheckedChange={(state) => onSavedChange(state === true)} />
        </Field>
      )}
    </div>
  )
}

export { RecoveryPhraseGrid }
