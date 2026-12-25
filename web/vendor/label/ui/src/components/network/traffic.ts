function isBidiControl(code: number): boolean {
  return (
    code === 0x061c ||
    code === 0x200e ||
    code === 0x200f ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2066 && code <= 0x2069)
  )
}

function isHiddenControl(code: number): boolean {
  return (code < 0x20 && code !== 0x09 && code !== 0x0a && code !== 0x0d) || (code >= 0x7f && code <= 0x9f)
}

export function sanitizeFlowText(text: string): string {
  let out = ""
  let start = 0
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index)
    if (!isBidiControl(code) && !isHiddenControl(code)) continue
    out += text.slice(start, index) + "�"
    start = index + 1
  }
  return start === 0 ? text : out + text.slice(start)
}
