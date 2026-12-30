import { CodeEditor, EditorTabs } from "@popcan/ui"
import { useState } from "react"
import type { ServerAppFiles } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { editorText } from "../skills-model"
import { helpAt } from "./fields"
import { OVERRIDE } from "./model"
import { COMPOSE } from "./own-files"

const ANSWERS = "answers"

/** The file of an app to read, as the editor shows it. */
export default function FileView({ files }: { files: ServerAppFiles }) {
  const [current, setCurrent] = useState(COMPOSE)
  const answers = Object.entries(files.answers ?? {})
    .map(([name, value]) => `${name}=${value}`)
    .join("\n")
  const texts = [
    { id: COMPOSE, label: COMPOSE, text: files.compose },
    { id: OVERRIDE, label: t("serverapps.file.own"), text: files.override ?? "" },
    { id: ANSWERS, label: t("serverapps.file.answers"), text: answers },
  ].filter(({ text }) => text.trim() !== "")
  const shown = texts.find(({ id }) => id === current) ?? texts[0]
  if (!shown) return null
  return (
    <div className="my-2 flex h-96 min-w-0 flex-col overflow-hidden rounded-lg border border-border">
      {texts.length > 1 && (
        <EditorTabs
          {...kitProps.editorTabs}
          label={t("serverapps.editor.tabs")}
          tabs={texts}
          value={shown.id}
          onValueChange={setCurrent}
        />
      )}
      <CodeEditor
        {...kitProps.codeEditor}
        docId={shown.id}
        ariaLabel={shown.label}
        language={shown.id === ANSWERS ? "ini" : "yaml"}
        value={editorText(shown.text)}
        readOnly
        help={shown.id === ANSWERS ? undefined : helpAt}
        className="min-h-0 flex-1"
      />
    </div>
  )
}
