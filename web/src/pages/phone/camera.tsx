import { CameraInputCard, LinkRow, LinkRowList, type CameraInputStatus } from "@popcan/ui"
import { MapPin } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { devicesCameraSet, devicesState, type DevicePrefs } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { startCameraFeed } from "../../lib/camera-feed"
import { CAMERA_TYPES, cameraFileProblem } from "../../lib/devices-model"
import { ErrorLine } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { errorText } from "../apps-model"
import { Page } from "../apps/parts"
import { PhoneHead, type PhoneProps } from "./parts"
import { PlaceDialog } from "./place"
import { ReadBefore } from "./read-before"

const placeIcon = <MapPin />

async function readBase64(file: File): Promise<string> {
  const buf = new Uint8Array(await file.arrayBuffer())
  let out = ""
  for (let i = 0; i < buf.length; i += 0x8000) out += String.fromCharCode(...buf.subarray(i, i + 0x8000))
  return btoa(out)
}

function isCamera(v: string): v is DevicePrefs["camera"] {
  return v === "back" || v === "front" || v === "both"
}

function CameraInput({ live, prefs, setPrefs }: Pick<PhoneProps, "live" | "prefs" | "setPrefs">) {
  const [status, setStatus] = useState<CameraInputStatus>("idle")
  const [reason, setReason] = useState<string>()
  const [file, setFile] = useState<File>()
  const [pending, setPending] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const feed = useRef<(() => void) | null>(null)
  useEffect(() => () => feed.current?.(), [])
  const mode = prefs?.cameraMode ?? "test-card"
  const camera = prefs?.camera ?? "back"
  const fail = (err: unknown) => {
    setStatus("error")
    setReason(errorText(err))
  }
  const stopFeed = () => {
    const stop = feed.current
    feed.current = null
    stop?.()
  }
  const start = () => {
    setReason(undefined)
    setPending(true)
    if (mode === "live") {
      stopFeed()
      feed.current = startCameraFeed(camera, {
        live: () => {
          setPending(false)
          setStatus("active")
        },
        end: (why) => {
          feed.current = null
          setPending(false)
          setStatus(why === "stopped" ? "idle" : why)
        },
      })
      return
    }
    let run: Promise<unknown>
    if (mode === "file") {
      if (!file) {
        setPending(false)
        return
      }
      run = readBase64(file)
        .then((data) => devicesCameraSet({ camera, source: "image", data }))
        .then(() => setStatus("active"))
    } else {
      run = devicesCameraSet({ camera, source: mode === "none" ? "black" : "bars" }).then(() => setStatus("active"))
    }
    run.catch(fail).finally(() => setPending(false))
  }
  const stop = () => {
    stopFeed()
    setPending(true)
    devicesCameraSet({ camera, source: "bars" })
      .then(() => setStatus("idle"))
      .catch(fail)
      .finally(() => setPending(false))
  }
  return (
    <>
      <CameraInputCard
        {...kitProps.cameraInputCard}
        mode={mode}
        onModeChange={(m) => {
          stopFeed()
          setStatus("idle")
          setPrefs({ cameraMode: m })
        }}
        status={status}
        errorReason={reason}
        cameras={[
          { id: "back", label: t("devices.camera.back") },
          { id: "front", label: t("devices.camera.front") },
          { id: "both", label: t("devices.camera.both") },
        ]}
        camera={camera}
        onCameraChange={(c) => {
          if (!isCamera(c)) return
          stopFeed()
          setStatus("idle")
          setPrefs({ camera: c })
        }}
        fileName={file?.name}
        fileKind="image"
        onChooseFile={() => picker.current?.click()}
        onStart={start}
        onStop={stop}
        pending={pending}
        disabledReason={live ? undefined : t("apps.phone.notReady")}
      />
      <input
        ref={picker}
        type="file"
        accept={CAMERA_TYPES.join(",")}
        hidden
        onChange={(e) => {
          const f = e.currentTarget.files?.[0]
          e.currentTarget.value = ""
          if (!f) return
          if (cameraFileProblem(f)) {
            setStatus("error")
            setReason(t("devices.camera.badFile"))
            return
          }
          setFile(f)
          setStatus("idle")
          setReason(undefined)
        }}
      />
    </>
  )
}

export function CameraPage({ live, prefs, prefsError, setPrefs }: PhoneProps) {
  const [placing, setPlacing] = useState(false)
  const state = useQuery(`device-state:${live}`, () => (live ? devicesState() : Promise.resolve(undefined)))
  const place = state.data?.location
  const line = !live
    ? t("apps.phone.place.needsPhone")
    : place
      ? `${place.latitude.toFixed(4)}, ${place.longitude.toFixed(4)}`
      : state.data
        ? t("apps.phone.place.none")
        : undefined
  return (
    <>
      <PhoneHead title={t("apps.phone.camera.title")} />
      <Page>
        <ErrorLine text={prefsError ?? (state.error && !state.data ? errorText(state.error) : undefined)} />
        {live && <ReadBefore what="state" />}
        <CameraInput live={live} prefs={prefs} setPrefs={setPrefs} />
        <LinkRowList>
          <LinkRow
            icon={placeIcon}
            label={t("apps.phone.place.title")}
            description={line}
            action={t("apps.phone.change")}
            disabled={!live}
            onClick={() => setPlacing(true)}
          />
        </LinkRowList>
      </Page>
      {placing ? <PlaceDialog current={place} onSaved={state.reload} onClose={() => setPlacing(false)} /> : null}
    </>
  )
}
