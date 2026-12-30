import { cn, CodeHighlight, Input } from "@popcan/ui"
import { useState } from "react"
import { t } from "../../i18n"
import { Act } from "../settings/quiet"
import { fieldText } from "./fields"
import { COMPOSE_FIELDS } from "./fields.gen"
import { EXAMPLES, exampleText, fitted, putPiece, type Example } from "./guide-model"

const Yaml = ({ text }: { text: string }) => (
  <pre
    dir="ltr"
    translate="no"
    className="min-w-0 overflow-x-auto rounded-lg bg-hover p-3 text-xs [scrollbar-width:thin]"
  >
    <CodeHighlight code={text} language="yaml" />
  </pre>
)

function AllFields() {
  const [query, setQuery] = useState("")
  const wanted = query.trim().toLowerCase()
  const shown = COMPOSE_FIELDS.filter((f) =>
    wanted
      ? f.path.toLowerCase().includes(wanted) || fieldText(f).toLowerCase().includes(wanted)
      : f.path.startsWith("x-popcan."),
  )
  return (
    <div className="grid min-w-0 gap-3 pt-2">
      <Input
        type="search"
        aria-label={t("serverapps.guide.search")}
        placeholder={t("serverapps.guide.search")}
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      {shown.length === 0 && <p className="text-sm text-muted-foreground">{t("serverapps.guide.none")}</p>}
      <dl className="grid min-w-0 gap-3 text-sm">
        {shown.map((f) => (
          <div key={f.path} className="grid min-w-0 gap-0.5">
            <dt dir="ltr" translate="no" className="font-mono text-xs [overflow-wrap:anywhere]">
              {f.path}
            </dt>
            <dd className="text-muted-foreground">{fieldText(f)}</dd>
            {f.use === "used" && (
              <dd dir="ltr" translate="no" className="font-mono text-xs [overflow-wrap:anywhere] text-muted-foreground">
                {f.example}
              </dd>
            )}
          </div>
        ))}
      </dl>
    </div>
  )
}

/** What a compose file can say to Popcan, with examples that go into the file at a press. */
export function GuideSide({
  text,
  onPut,
  onLine,
  className,
}: {
  /** The compose file as it stands there now */
  text: string
  onPut: (example: Example) => void
  onLine: (line: number) => void
  className?: string
}) {
  const [every, setEvery] = useState(false)
  return (
    <section
      aria-label={t("serverapps.guide.title")}
      className={cn(
        "flex min-h-0 min-w-0 flex-col gap-7 overflow-y-auto px-5 py-4 [scrollbar-width:thin] max-md:px-4",
        className,
      )}
    >
      <div className="grid gap-1">
        <h2 className="text-title font-medium">{t("serverapps.guide.title")}</h2>
        <p className="text-sm text-pretty text-muted-foreground">{t("serverapps.guide.text")}</p>
      </div>
      {EXAMPLES.map((example) => {
        const pieces = fitted(example, text)
        const places = pieces.map((p) => putPiece(text, p))
        const there = places.flatMap((p) => ("there" in p ? [p.there] : []))
        const line = there.length === places.length ? there[0] : undefined
        const byHand = places.some((p) => "no" in p)
        const title = t(example.title)
        return (
          <section key={example.id} aria-label={title} className="grid min-w-0 gap-2">
            <h3 className="text-sm font-medium">{title}</h3>
            <p className="text-sm text-pretty text-muted-foreground">{t(example.text)}</p>
            <Yaml text={exampleText(pieces)} />
            {line !== undefined ? (
              <Act
                className="justify-self-start"
                aria-label={`${title}: ${t("serverapps.guide.there", { line })}`}
                onClick={() => onLine(line)}
              >
                {t("serverapps.guide.there", { line })}
              </Act>
            ) : byHand ? (
              <p className="text-sm text-muted-foreground">{t("serverapps.guide.byHand")}</p>
            ) : (
              <Act
                className="justify-self-start"
                aria-label={`${t("serverapps.guide.put")}: ${title}`}
                onClick={() => onPut(example)}
              >
                {t("serverapps.guide.put")}
              </Act>
            )}
          </section>
        )
      })}
      <details className="min-w-0" onToggle={(e) => setEvery(e.currentTarget.open)}>
        <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
          {t("serverapps.guide.all")}
        </summary>
        {every && <AllFields />}
      </details>
    </section>
  )
}
