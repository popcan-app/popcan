import { CodeEditor } from "@popcan/ui"
import { packText } from "../../api/pack-files"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { editorText, languageOf } from "../skills-model"

const NOT_TEXT = /\.(png|webp|jpe?g|gif|ico|woff2?)$/i

/** One file of a pack to read. */
export default function FilesView({
  source,
  pack,
  digest,
  path,
}: {
  source: string
  pack: string
  digest: string
  path: string
}) {
  const binary = NOT_TEXT.test(path)
  const q = useQuery(`pack-file:${source}:${pack}:${digest}:${path}`, () =>
    binary ? Promise.resolve(null) : packText(source, pack, path).then((text) => text ?? null),
  )
  return (
    <Loaded q={q}>
      {(text) =>
        text === null ? (
          <p className="text-sm text-muted-foreground">{t("packs.files.notText")}</p>
        ) : (
          <div className="flex h-96 min-w-0 flex-col overflow-hidden rounded-lg border border-border">
            <CodeEditor
              {...kitProps.codeEditor}
              docId={path}
              ariaLabel={t("packs.files.of", { name: path })}
              language={languageOf(path)}
              value={editorText(text)}
              readOnly
              className="min-h-0 flex-1"
            />
          </div>
        )
      }
    </Loaded>
  )
}
