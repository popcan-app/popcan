export function brandA11y(decorative: boolean, label: string) {
  return decorative
    ? { role: undefined, "aria-label": undefined, "aria-labelledby": undefined, "aria-hidden": true as const }
    : { role: "img", "aria-label": label, "aria-hidden": undefined }
}
