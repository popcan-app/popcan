import { Button, RecoveryPhraseGrid } from "@popcan/ui"
import { useState } from "react"
import { linkIdKept, linkIdWords, type LinkStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { phraseWords } from "./link-id-model"
import { Act, Dlg, Row } from "./quiet"

/** The row that shows the 12 words again and asks for them until the owner says that they are kept. */
export function LinkWordsRow({ status, reload }: { status: LinkStatus; reload: () => void }) {
  const [words, setWords] = useState<string[]>()
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)
  const close = () => {
    setWords(undefined)
    setCopied(false)
  }
  const show = () => {
    setBusy(true)
    void attempt(() => linkIdWords().then((id) => setWords(phraseWords(id.phrase)))).then(() => setBusy(false))
  }
  const kept = () =>
    void attempt(() =>
      linkIdKept().then(() => {
        close()
        reload()
      }),
    )
  return (
    <>
      <Row
        label={t("linkid.words.row.label")}
        hint={
          status.wordsKept ? (
            t("linkid.words.row.hint")
          ) : (
            <span className="text-warn">{t("linkid.words.row.open")}</span>
          )
        }
      >
        <Act disabled={busy} onClick={show}>
          {t("linkid.words.show")}
        </Act>
      </Row>
      {words && (
        <Dlg
          onClose={close}
          title={t("linkid.show.title")}
          description={t("linkid.show.description")}
          sticky
          footer={
            status.wordsKept ? (
              <Button variant="neutral" onClick={close}>
                {t("common.action.done")}
              </Button>
            ) : (
              <>
                <Button onClick={close}>{t("linkid.words.later")}</Button>
                <Button variant="neutral" onClick={kept}>
                  {t("linkid.words.kept")}
                </Button>
              </>
            )
          }
        >
          <RecoveryPhraseGrid
            {...kitProps.recoveryPhraseGrid}
            words={words}
            copied={copied}
            onCopy={() => copy(words.join(" "), () => setCopied(true))}
          />
        </Dlg>
      )}
    </>
  )
}
