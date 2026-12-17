import { devicesSettings, devicesState } from "../api/api.gen"

const ROTATIONS = ["0", "1", "2", "3"] as const

export async function rotateScreen(): Promise<void> {
  const st = await devicesState()
  const i = Math.max(
    0,
    ROTATIONS.findIndex((r) => r === st.rotation),
  )
  await devicesSettings({ rotation: ROTATIONS[(i + 1) % ROTATIONS.length] })
}
