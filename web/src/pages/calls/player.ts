import { useEffect, useState, useSyncExternalStore } from "react"
import { callsHeard } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import { audioPath, type CallSide } from "./calls-model"

interface AudioState {
  id?: string
  side: CallSide
  playing: boolean
  loading: boolean
  position: number
}

const idle: AudioState = { side: "both", playing: false, loading: false, position: 0 }

class CallPlayer {
  private el: HTMLAudioElement | null = null
  private state: AudioState = idle
  private readonly subs = new Set<() => void>()

  subscribe = (f: () => void) => {
    this.subs.add(f)
    return () => {
      this.subs.delete(f)
    }
  }

  snapshot = () => this.state

  private set(next: Partial<AudioState>) {
    this.state = { ...this.state, ...next }
    for (const f of this.subs) f()
  }

  private audio(): HTMLAudioElement | null {
    if (this.el || typeof Audio === "undefined") return this.el
    const el = new Audio()
    el.preload = "none"
    el.addEventListener("timeupdate", () => this.set({ position: el.currentTime }))
    el.addEventListener("playing", () => this.set({ playing: true, loading: false }))
    el.addEventListener("pause", () => this.set({ playing: false, loading: false }))
    el.addEventListener("error", () => this.set({ playing: false, loading: false }))
    el.addEventListener("ended", () => this.set({ playing: false, loading: false, position: 0 }))
    this.el = el
    return el
  }

  /** Puts the needle somewhere without playing. */
  seek(id: string, at: number) {
    const el = this.audio()
    if (!el) return
    if (this.state.id !== id) {
      el.src = audioPath(id, "both")
      this.set({ id, side: "both", playing: false, loading: false })
    }
    el.currentTime = at
    this.set({ position: at })
  }

  /** Answers whether it plays: a pause that comes first is no failure. */
  play(id: string, side: CallSide, at?: number): Promise<boolean> {
    const el = this.audio()
    if (!el) return Promise.reject(new Error("no audio"))
    const from = at ?? (this.state.id === id ? this.state.position : 0)
    if (this.state.id !== id || this.state.side !== side) el.src = audioPath(id, side)
    if (Math.abs(el.currentTime - from) > 0.01) el.currentTime = from
    this.set({ id, side, loading: true, position: from })
    return el.play().then(
      () => true,
      (e: unknown) => {
        this.set({ playing: false, loading: false })
        if (e instanceof DOMException && e.name === "AbortError") return false
        throw e
      },
    )
  }

  pause() {
    this.el?.pause()
  }

  stop() {
    this.el?.pause()
    this.el?.removeAttribute("src")
    this.state = idle
  }
}

export interface OnePlayer {
  playing: boolean
  loading: boolean
  started: boolean
  position: number
  side: CallSide
  toggle: () => void
  seek: (at: number) => void
  playFrom: (at: number) => void
  onSide: (side: CallSide) => void
}

/** One player for all recordings on a page, so that only one is heard at a time. */
export function useCallPlayer() {
  const [player] = useState(() => new CallPlayer())
  const state = useSyncExternalStore(player.subscribe, player.snapshot)
  useEffect(() => () => player.stop(), [player])
  return (id: string, heard: boolean): OnePlayer => {
    const mine = state.id === id
    const side = mine ? state.side : "both"
    const play = (as: CallSide, at?: number) =>
      void attempt(async () => {
        if ((await player.play(id, as, at)) && !heard) callsHeard({ id }).catch(() => {})
      })
    return {
      playing: mine && state.playing,
      loading: mine && state.loading,
      started: mine && (state.playing || state.loading || state.position > 0),
      position: mine ? state.position : 0,
      side,
      toggle: () => (mine && state.playing ? player.pause() : play(side)),
      seek: (at) => player.seek(id, at),
      playFrom: (at) => play(side, at),
      onSide: (next) => play(next),
    }
  }
}
