import { Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import { voicePhraseAdd, voicePhraseDelete, voicePhrases, voicePhrasesForget } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine, useAct } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { useVoice } from "../../lib/use-voice"
import { useVoiceReady, VoiceBar } from "../voice-bar"
import { Act, Ask, Dlg, DlgActions, Group, NoRows, Row } from "./quiet"

function Recorder({ onSaid }: { onSaid: (said: string) => void }) {
  const voice = useVoice({
    onPhrase: (text) => {
      onSaid(text)
      announce(t("a11y.voice.phrase.recorded", { said: text }))
    },
  })
  return (
    <div className="grid gap-1">
      <p className="text-xs text-muted-foreground">{t("settings.voice.phrases.recording")}</p>
      <VoiceBar voice={voice} />
    </div>
  )
}

function AddPhrase({ onClose, reload }: { onClose: () => void; reload: () => void }) {
  const form = useId()
  const { ready } = useVoiceReady()
  const [said, setSaid] = useState("")
  const [means, setMeans] = useState("")
  const [recording, setRecording] = useState(false)
  const { busy, error, act } = useAct(reload)
  const full = said.trim() !== "" && means.trim() !== ""
  return (
    <Dlg
      onClose={onClose}
      title={t("settings.voice.phrases.dialog")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("settings.voice.phrases.add")}
          busy={busy !== undefined}
          disabled={!full}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (full) act("add", () => voicePhraseAdd({ said: said.trim(), means: means.trim() }).then(onClose))
        }}
      >
        <Field label={t("settings.voice.phrases.said")}>
          <Input value={said} maxLength={200} onChange={(e) => setSaid(e.target.value)} />
        </Field>
        <Field label={t("settings.voice.phrases.means")}>
          <Input value={means} maxLength={200} onChange={(e) => setMeans(e.target.value)} />
        </Field>
      </form>
      {recording ? (
        <Recorder onSaid={setSaid} />
      ) : (
        ready && (
          <Act className="justify-self-start" onClick={() => setRecording(true)}>
            {t("settings.voice.phrases.record")}
          </Act>
        )
      )}
      <ErrorLine text={error} />
    </Dlg>
  )
}

/** The owner's own ways of saying commands: another word for one, or how speech writes it down for them. */
export function Phrases() {
  const q = useQuery("voice-phrases", () => voicePhrases())
  const [open, setOpen] = useState<"add" | "forget">()
  const close = () => setOpen(undefined)
  const some = (q.data?.phrases?.length ?? 0) > 0
  return (
    <Group
      title={t("settings.voice.phrases.title")}
      description={t("settings.voice.phrases.description")}
      action={
        <>
          {some && (
            <Act variant="quiet" onClick={() => setOpen("forget")}>
              {t("settings.voice.phrases.forget")}
            </Act>
          )}
          <Act aria-label={t("settings.voice.phrases.dialog")} onClick={() => setOpen("add")}>
            {t("settings.voice.phrases.add")}
          </Act>
        </>
      }
    >
      <Loaded q={q}>
        {({ phrases }) =>
          phrases?.length ? (
            phrases.map((p) => (
              <Row key={p.id} label={t("settings.voice.phrases.entry", { said: p.said, means: p.means })}>
                <Act
                  variant="danger-ghost"
                  aria-label={t("settings.action.deleteOf", { name: p.said })}
                  onClick={() => void attempt(() => voicePhraseDelete({ id: p.id }).then(q.reload))}
                >
                  {t("common.action.delete")}
                </Act>
              </Row>
            ))
          ) : (
            <NoRows>{t("settings.voice.phrases.empty")}</NoRows>
          )
        }
      </Loaded>
      {open === "add" && <AddPhrase onClose={close} reload={q.reload} />}
      <Ask
        open={open === "forget"}
        onClose={close}
        title={t("settings.voice.phrases.forgetQuestion")}
        description={t("settings.voice.phrases.forgetHint")}
        confirm={t("settings.voice.phrases.forget")}
        tone="danger"
        onConfirm={() =>
          void attempt(() =>
            voicePhrasesForget().then(() => {
              announce(t("settings.voice.phrases.forgotten"))
              q.reload()
            }),
          )
        }
      />
    </Group>
  )
}
