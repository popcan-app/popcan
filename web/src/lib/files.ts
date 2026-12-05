export function pickText(accept: string, maxBytes: number): Promise<string | null> {
  return new Promise((resolve) => {
    const input = document.createElement("input")
    input.type = "file"
    input.accept = accept
    input.addEventListener("change", () => {
      const file = input.files?.[0]
      if (!file || file.size > maxBytes) {
        resolve(null)
        return
      }
      void file.text().then(resolve)
    })
    input.click()
  })
}

export function splitLines(text: string, max: number): string[] {
  return text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
    .slice(0, max)
}
