import { describe, expect, test } from "bun:test"
import type { DevToolsEntry } from "@/api/client"
import { rebase } from "@/lib/mitm"

const line = (start: number, end: number, wall: number): DevToolsEntry => ({
  t: 0,
  type: "request",
  target: "mitm",
  wall,
  request: { id: "1", start, response: start + 10, end, method: "GET", url: "https://example.com/" },
})

describe("rebase", () => {
  test("moves agent clock times to milliseconds since the origin", () => {
    const origin = 1_000_000 - 550 + 500
    const r = rebase(line(500, 550, 1_000_000), origin).request!
    expect(r.start).toBe(0)
    expect(r.response).toBe(10)
    expect(r.end).toBe(50)
  })

  test("keeps lines without a wall clock", () => {
    const e = { ...line(1, 2, 0), wall: undefined }
    expect(rebase(e, 5)).toBe(e)
  })
})
