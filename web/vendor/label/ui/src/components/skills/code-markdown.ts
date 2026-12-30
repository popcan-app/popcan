import type { StreamParser } from "@codemirror/language"

interface State {
  fence: string
}

/** The few colours a note needs: headings, code, emphasis, links and lists. */
export const markdownMode: StreamParser<State> = {
  name: "markdown",
  startState: () => ({ fence: "" }),
  token(stream, state) {
    if (stream.sol()) {
      const fence = stream.match(/^\s{0,3}(```+|~~~+)/)
      const mark = Array.isArray(fence) ? (fence[1] ?? "") : ""
      if (mark !== "") {
        if (state.fence === "") state.fence = mark
        else if (mark.startsWith(state.fence)) state.fence = ""
        stream.skipToEnd()
        return "string"
      }
    }
    if (state.fence !== "") {
      stream.skipToEnd()
      return "string"
    }
    if (stream.sol()) {
      if (stream.match(/^\s{0,3}#{1,6}\s/)) {
        stream.skipToEnd()
        return "heading"
      }
      if (stream.match(/^\s*>\s?/)) return "comment"
      if (stream.match(/^\s*(?:[-*+]|\d{1,9}[.)])\s/)) return "atom"
    }
    if (stream.match(/^`[^`]{1,500}`/)) return "string"
    if (stream.match(/^\*\*[^*\s][^*]{0,500}\*\*/)) return "strong"
    if (stream.match(/^_[^_\s][^_]{0,500}_(?!\w)/)) return "emphasis"
    if (stream.match(/^\[[^\]]{0,500}\]\([^)\s]{0,2000}\)/)) return "link"
    if (stream.match(/^https?:\/\/[^\s)>]{1,2000}/)) return "link"
    stream.next()
    stream.eatWhile(/[^\s`*_[h]/)
    return null
  },
}
