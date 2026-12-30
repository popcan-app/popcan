import { Cutter, type Step } from "./cut"
import type { Device } from "./device"
import { Ledger } from "./ledger"
import { SocketEngine, type Connect } from "./socket-engine"
import type { Clock, Ear, EarOptions, Hearing } from "./types"
import { RATE } from "./wire"

/** Hearing for the panel: it finds the phrases itself and has each written down on this device or on the server. */
export function makeHearing(device: Device, connect: Connect, clock: Clock): Hearing {
  return {
    open(o: EarOptions): Ear {
      const cutter = o.cut && new Cutter(o.cut)
      let open = false
      const choice = () => device.choice(o.use, o.language)
      const ledger = new Ledger({
        engines: {
          device: (answer) =>
            device.recogniser.engine(
              () => {
                const { kit, live } = choice()
                if (kit) device.use(kit)
                return { tongue: kit?.tongue ?? {}, live: o.live && live }
              },
              (a) => {
                if (a.type === "text" && a.text) device.wrote()
                answer(a)
              },
            ),
          server: (answer) => new SocketEngine(o.use, connect, answer, clock),
        },
        place: () => {
          void device.prepare()
          return choice().place
        },
        patience: (samples) => device.patience(samples, RATE),
        on: (e) => o.on(e),
        clock,
      })
      const follow = (steps: readonly Step[]) => {
        for (const s of steps) {
          if (s.type === "start") {
            ledger.begin()
            o.on({ type: "speech" })
          } else if (s.type === "sound") ledger.push(s.pcm)
          else if (s.kept) ledger.end()
          else ledger.forget()
        }
      }
      const unwatch = device.subscribe(() => {
        if (choice().place === "server") ledger.leaveDevice()
      })
      device.opened()
      return {
        push(pcm) {
          device.hears()
          if (cutter) {
            follow(cutter.push(pcm))
            return
          }
          if (!open) ledger.begin()
          open = true
          ledger.push(pcm)
        },
        end() {
          if (cutter) follow(cutter.end())
          else if (open) ledger.end()
          open = false
        },
        cancel() {
          open = false
          cutter?.reset()
          ledger.cancel()
        },
        again: () => ledger.again(),
        close() {
          unwatch()
          ledger.close()
        },
      }
    },
  }
}
