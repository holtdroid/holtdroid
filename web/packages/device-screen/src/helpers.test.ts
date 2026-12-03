import { describe, expect, test } from "bun:test"
import { formatBitRate, streamRate } from "./live-screen"
import { screenQuery } from "./scrcpy"
import { retryDelay } from "./use-device-screen"
import { agentHTTPURL, agentSocketURL, authHeaders } from "./urls"

describe("agentSocketURL", () => {
  const cases: { name: string; base: string; origin: string; want: string }[] = [
    {
      name: "path on https",
      base: "/s/fake/abc/agent",
      origin: "https:",
      want: "wss://portal.example/s/fake/abc/agent/display/scrcpy",
    },
    {
      name: "path on http",
      base: "/s/fake/abc/agent",
      origin: "http:",
      want: "ws://portal.example/s/fake/abc/agent/display/scrcpy",
    },
    {
      name: "absolute https base",
      base: "https://agent.example/x/",
      origin: "http:",
      want: "wss://agent.example/x/display/scrcpy",
    },
    {
      name: "ws base kept",
      base: "ws://agent.example:8080",
      origin: "https:",
      want: "ws://agent.example:8080/display/scrcpy",
    },
  ]
  for (const c of cases) {
    test(c.name, () => {
      expect(agentSocketURL(c.base, "scrcpy", { protocol: c.origin, host: "portal.example" })).toBe(c.want)
    })
  }
})

test("agentHTTPURL", () => {
  expect(agentHTTPURL("/s/a/b/agent/", "/v1/device")).toBe("/s/a/b/agent/v1/device")
  expect(agentHTTPURL("https://agent.example", "/v1/device")).toBe("https://agent.example/v1/device")
})

test("authHeaders", () => {
  expect(authHeaders(undefined)).toEqual({})
  expect(authHeaders("hd_x")).toEqual({ Authorization: "Bearer hd_x" })
})

describe("retryDelay", () => {
  const cases: [number, number][] = [
    [0, 500],
    [1, 1000],
    [3, 4000],
    [4, 5000],
    [10, 5000],
  ]
  for (const [attempt, want] of cases) test(`attempt ${attempt}`, () => expect(retryDelay(attempt)).toBe(want))
})

test("streamRate", () => {
  expect(streamRate({ frames: 10, skipped: 1, bytes: 1000 }, { frames: 70, skipped: 4, bytes: 251_000 }, 2)).toEqual({
    fps: 30,
    bitrate: 1_000_000,
    dropped: 3,
  })
})

describe("formatBitRate", () => {
  const cases: [number, string][] = [
    [500_000, "500 kb/s"],
    [999_499, "999 kb/s"],
    [1_000_000, "1.0 Mb/s"],
    [4_250_000, "4.3 Mb/s"],
  ]
  for (const [bps, want] of cases) test(want, () => expect(formatBitRate(bps)).toBe(want))
})

describe("screenQuery", () => {
  test("read-write", () => {
    expect(screenQuery({ codec: "h264", maxSize: 1280, maxFps: 30, bitRate: 4_000_000 })).toBe(
      "codec=h264&maxSize=1280&maxFps=30&bitRate=4000000",
    )
  })
  test("read-only", () => {
    expect(screenQuery({ codec: "av1", maxSize: 0, maxFps: 0, bitRate: 1, readOnly: true })).toBe(
      "codec=av1&maxSize=0&maxFps=0&bitRate=1&readonly=1",
    )
  })
})
