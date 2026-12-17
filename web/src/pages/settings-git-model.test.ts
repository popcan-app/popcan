import { describe, expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { cloneCommand, gitKeyProblem, gitPort, gitSettling } from "./settings-git-model"

describe("git access", () => {
  test("says why a key was not taken", () => {
    expect(gitKeyProblem(new ApiError(422, "paste the one line of the .pub file"))).toBe("invalid")
    expect(gitKeyProblem(new ApiError(409, "the key is there already"))).toBe("exists")
    expect(gitKeyProblem(new ApiError(409, "too many keys"))).toBe("full")
    expect(gitKeyProblem(new ApiError(500, "x"))).toBe("failed")
    expect(gitKeyProblem(new Error("x"))).toBe("failed")
  })

  test("reads a port", () => {
    expect(gitPort(" 2222 ")).toBe(2222)
    for (const bad of ["", "22", "1023", "65536", "2222x", "-2222", "2e3"]) expect(gitPort(bad)).toBeUndefined()
  })

  test("writes the clone command", () => {
    expect(cloneCommand({ user: "git", port: 2222, path: "/workspace.git" }, "popcan.lan")).toBe(
      "git clone ssh://git@popcan.lan:2222/workspace.git popcan-skills",
    )
    expect(cloneCommand({ user: "git", port: 2222, path: "/workspace.git" }, "[fd00::1]")).toContain("@[fd00::1]:2222/")
  })

  test("waits only while the port is on its way", () => {
    expect(gitSettling({ enabled: true, listening: false })).toBe(true)
    expect(gitSettling({ enabled: false, listening: true })).toBe(true)
    expect(gitSettling({ enabled: true, listening: true })).toBe(false)
    expect(gitSettling({ enabled: true, listening: false, error: "x" })).toBe(false)
  })
})
