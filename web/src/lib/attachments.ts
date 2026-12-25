import { useEffect, useRef, useState } from "react"
import { agentFileDelete, type ChatFile } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { errorText } from "./act"
import { bytes } from "./format"

export const MAX_FILE_BYTES = 20 * 1024 * 1024
export const MAX_FILES = 10

type Post = (url: string, init: RequestInit) => Promise<Response>

/** Keeps a file on the server until the message it belongs to is sent. */
export async function uploadAttachment(file: File, signal: AbortSignal, post: Post = fetch): Promise<ChatFile> {
  if (file.size > MAX_FILE_BYTES) throw new Error(t("agentp.file.tooLarge", { limit: bytes(MAX_FILE_BYTES) }))
  const res = await post(`/api/v1/agent/files?${new URLSearchParams({ name: file.name })}`, {
    method: "POST",
    credentials: "same-origin",
    headers: { "X-Popcan": "1", "Content-Type": "application/octet-stream" },
    body: file,
    signal,
  })
  const answer = (await res.json().catch(() => ({}))) as Partial<ChatFile> & { detail?: unknown }
  if (!res.ok) throw new ApiError(res.status, typeof answer.detail === "string" ? answer.detail : "")
  return answer as ChatFile
}

export function attachmentUrl(chat: string, file: string, picture = false): string {
  const path = `/api/v1/agent/chats/${encodeURIComponent(chat)}/files/${encodeURIComponent(file)}`
  return picture ? `${path}?picture=true` : path
}

const kept = new Map<string, readonly ChatFile[]>()

export interface Attachments {
  files: readonly ChatFile[]
  /** The name of the file on its way. */
  uploading: string | undefined
  add: (files: readonly File[]) => Promise<void>
  cancel: () => void
  remove: (file: ChatFile) => void
  /** Hands over the files for a message; put takes them back when it did not go. */
  take: () => ChatFile[]
  put: (files: readonly ChatFile[]) => void
}

/** The files of the message being written in a chat, or on Home for an empty id. They outlive the page like its text. */
export function useAttachments(chat: string, onError: (text: string | undefined) => void): Attachments {
  const [files, setFiles] = useState(() => kept.get(chat) ?? [])
  const [uploading, setUploading] = useState<string>()
  const job = useRef<AbortController>(null)
  useEffect(() => () => job.current?.abort(), [])
  const change = (next: readonly ChatFile[]) => {
    kept.set(chat, next)
    setFiles(next)
  }
  const now = () => kept.get(chat) ?? []
  const add = async (picked: readonly File[]) => {
    if (job.current) return
    const stop = new AbortController()
    job.current = stop
    onError(undefined)
    for (const file of picked) {
      if (now().length >= MAX_FILES) {
        onError(t("agentp.file.tooMany", { count: MAX_FILES }))
        break
      }
      setUploading(file.name)
      try {
        const done = await uploadAttachment(file, stop.signal)
        change([...now(), done])
      } catch (e) {
        if (!stop.signal.aborted) onError(t("agentp.file.failed", { name: file.name, reason: errorText(e) }))
        break
      }
    }
    job.current = null
    setUploading(undefined)
  }
  return {
    files,
    uploading,
    add,
    cancel: () => job.current?.abort(),
    remove: (file) => {
      change(now().filter((f) => f.id !== file.id))
      agentFileDelete({ id: file.id }).catch(() => undefined)
    },
    take: () => {
      const taken = [...now()]
      change([])
      return taken
    },
    put: (back) => change([...back, ...now()]),
  }
}
