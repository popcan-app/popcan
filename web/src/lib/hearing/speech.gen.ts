// Made from the schemas of github.com/popcan-app/contracts/speech. Do not edit.

export const LISTEN_PATH = "/api/v1/voice/listen"
export const OFFER_PATH = "/api/v1/speech/place"
export const FILES_PATH = "/api/v1/speech/files/"
export const RATE = 16000
export const FRAME_SAMPLES = 320
export const MAX_PHRASE = 480000
export const MAX_SOUND = 32000
export const MAX_WAITING = 4
export const MAX_TEXT = 4000
export const CAPTION_END_MS = 500
export const CAPTION_MAX_MS = 8000

export const uses = ["chat", "call", "phone"] as const
export type Use = (typeof uses)[number]

export type CancelMessage = {
  type: "cancel"
}

export type EndMessage = {
  type: "end"
}

export type StartMessage = {
  type: "start"
  phrase: number
  use: Use
}

export type DeviceMessage = StartMessage | EndMessage | CancelMessage

export const codes = ["unset", "cloud", "consent", "refused", "timeout", "busy", "bad_input", "failed"] as const
export type Code = (typeof codes)[number]

export type ErrorMessage = {
  type: "error"
  code: Code
  phrase?: number
}

export type HeardMessage = {
  type: "heard"
  phrase: number
}

export type NothingMessage = {
  type: "nothing"
  phrase: number
}

export type PartialMessage = {
  type: "partial"
  phrase: number
  text: string
}

export type ReadyMessage = {
  type: "ready"
  rate: 16000
  endOfSpeechMs: number
}

export type TranscriptMessage = {
  type: "transcript"
  phrase: number
  text: string
}

export type ServerMessage =
  | ReadyMessage
  | HeardMessage
  | PartialMessage
  | TranscriptMessage
  | NothingMessage
  | ErrorMessage

export const kinds = ["recognizer", "speech", "language"] as const
export type Kind = (typeof kinds)[number]

export const needs = ["relaxed-simd"] as const
export type Need = (typeof needs)[number]

export const places = ["device", "server"] as const
export type Place = (typeof places)[number]

export const reasons = ["consent", "key", "here", "other"] as const
export type Reason = (typeof reasons)[number]

export type Asset = {
  file: string
  bytes: number
  sha256: string
}

export type Clip = {
  file: string
  bytes: number
  sha256: string
  language: string
  text: string
}

export type Language = {
  code: string
  codes: string[]
}

export type Model = {
  name: string
  kind: Kind
  files: Asset[]
  clip?: Clip
  languages?: Language[]
}

export type Permit = {
  device: boolean
  reason?: Reason
}

export type Permits = {
  chat: Permit
  call: Permit
  phone: Permit
}

export type Program = {
  file: string
  bytes: number
  sha256: string
  needs: Need[]
}

export type Offer = {
  here: boolean
  live: boolean
  uses: Permits
  programs: Program[]
  models: Model[]
}
