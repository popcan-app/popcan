export const PROFILES = ["screenReader", "switch", "voice", "largeText"] as const
export type Profile = (typeof PROFILES)[number]

const SETTINGS: Record<Profile, Readonly<Record<string, string>>> = {
  screenReader: { "a11y.mode": "on", "a11y.reading": "visible", "a11y.view": "text" },
  switch: { "a11y.mode": "on", "a11y.reading": "visible", "a11y.density": "large", "a11y.reduceMotion": "on" },
  voice: { "a11y.mode": "on", "a11y.reading": "visible", "a11y.density": "large" },
  largeText: { "a11y.density": "large", "a11y.contrast": "more" },
}

/** The settings each answer to "How do you use your computer?" changes; everything else stays as it is. */
export function profileSettings(p: Profile): Readonly<Record<string, string>> {
  return SETTINGS[p]
}
