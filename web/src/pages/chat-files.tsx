import { Chip, TextButton } from "@popcan/ui"
import { FileText, Image as ImageIcon, X } from "lucide-react"
import { useRef, type ReactNode } from "react"
import type { ChatFile } from "../api/api.gen"
import { t } from "../i18n"
import { attachmentUrl, type Attachments } from "../lib/attachments"
import { bytes } from "../lib/format"

/** The files of a message that is still being written; a press on one takes it out. */
export function FileChips({
  files,
  disabled,
  onRemove,
}: {
  files: readonly ChatFile[]
  disabled: boolean
  onRemove: (file: ChatFile) => void
}) {
  return files.map((f) => (
    <Chip
      key={f.id}
      disabled={disabled}
      aria-label={t("agentp.file.remove", { name: f.name })}
      title={t("agentp.file.remove", { name: f.name })}
      onClick={() => onRemove(f)}
    >
      {f.kind === "picture" ? <ImageIcon aria-hidden /> : <FileText aria-hidden />}
      <bdi className="max-w-48 min-w-0 truncate">{f.name}</bdi>
      <span className="shrink-0 opacity-70">{bytes(f.size)}</span>
      <X aria-hidden />
    </Chip>
  ))
}

/** What the paperclip of a composer needs: the hidden field, and the reason to wait while a file goes up. */
export function useFilePicker(attachments: Attachments): { field: ReactNode; pick: () => void; busy: ReactNode } {
  const input = useRef<HTMLInputElement>(null)
  return {
    pick: () => input.current?.click(),
    busy:
      attachments.uploading === undefined ? undefined : (
        <>
          {t("agentp.file.uploading", { name: attachments.uploading })}{" "}
          <TextButton onClick={attachments.cancel}>{t("common.action.cancel")}</TextButton>
        </>
      ),
    field: (
      <input
        ref={input}
        type="file"
        multiple
        hidden
        onChange={(e) => {
          const files = [...(e.target.files ?? [])]
          e.target.value = ""
          if (files.length > 0) void attachments.add(files)
        }}
      />
    ),
  }
}

/** The files that came with the messages of a chat. */
export function MessageFiles({ chat, files }: { chat: string; files: readonly ChatFile[] }) {
  return (
    <div className="flex min-w-0 flex-wrap justify-end gap-1.5">
      {files.map((f) => (
        <a
          key={f.id}
          href={attachmentUrl(chat, f.id)}
          download={f.name}
          aria-label={t("agentp.file.download", { name: f.name })}
          title={f.name}
          className="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-lg bg-muted px-2 py-1 text-xs text-muted-foreground outline-hidden hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-3.5 [&_svg]:shrink-0"
        >
          {f.kind === "picture" ? (
            <img
              src={attachmentUrl(chat, f.id, true)}
              alt={f.name}
              loading="lazy"
              decoding="async"
              className="max-h-40 min-h-10 max-w-full min-w-10 rounded-md object-contain"
            />
          ) : (
            <>
              <FileText aria-hidden />
              <bdi className="min-w-0 truncate">{f.name}</bdi>
              <span className="shrink-0 opacity-70">{bytes(f.size)}</span>
            </>
          )}
        </a>
      ))}
    </div>
  )
}
