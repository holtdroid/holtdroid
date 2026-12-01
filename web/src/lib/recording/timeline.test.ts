import { describe, expect, test } from "bun:test"
import type { RecordingEvent, RecordingManifest } from "@/api/client"
import {
  clock,
  markerRowLayout,
  parseLogcat,
  rotationAt,
  runEnd,
  runStart,
  segmentAt,
  segmentsOf,
  sizeChanges,
  Telemetry,
} from "@/lib/recording/timeline"

describe("parseLogcat", () => {
  test("recording time and threadtime fields", () => {
    const lines = parseLogcat(
      "00:01:02.345  10-25 12:00:05.000  1234  1240 E chromium: Uncaught TypeError\n" +
        "01:00:00.000  -- 3 lines dropped --\n",
    )
    expect(lines[0]).toMatchObject({
      t: 62_345,
      pid: "1234",
      level: "E",
      tag: "chromium",
      message: "Uncaught TypeError",
    })
    expect(lines[1]).toMatchObject({ t: 3_600_000, level: "I", message: "-- 3 lines dropped --" })
  })
})

describe("segments", () => {
  const manifest = {
    epochs: [
      {
        init: "init-0.mp4",
        codec: "avc1.42c01e",
        width: 360,
        height: 640,
        segments: [{ file: "seg-1.m4s", start: 0, duration: 2000, size: 1 }],
      },
      {
        init: "init-1.mp4",
        codec: "avc1.42c01e",
        width: 640,
        height: 360,
        segments: [
          { file: "seg-2.m4s", start: 3000, duration: 2000, size: 1 },
          { file: "seg-3.m4s", start: 5000, duration: 2000, size: 1 },
        ],
      },
    ],
  } as RecordingManifest

  test("flattens epochs in time order and finds the segment at a time", () => {
    const segs = segmentsOf(manifest)
    expect(segs.map((s) => [s.file, s.init])).toEqual([
      ["seg-1.m4s", "init-0.mp4"],
      ["seg-2.m4s", "init-1.mp4"],
      ["seg-3.m4s", "init-1.mp4"],
    ])
    expect(segmentAt(segs, -1)).toBe(-1)
    expect(segmentAt(segs, 2500)).toBe(0)
    expect(segmentAt(segs, 5000)).toBe(2)
    expect(segmentAt(segs, 99_000)).toBe(2)
  })
})

const seg = (file: string, init: string, key: boolean) => ({
  file,
  init,
  key,
  start: 0,
  duration: 1,
  size: 1,
  width: 1,
  height: 1,
})

test("runs of segments start at a key frame", () => {
  const segs = [
    seg("a", "i0", true),
    seg("b", "i0", false),
    seg("c", "i0", false),
    seg("d", "i0", true),
    seg("e", "i1", false),
  ]
  expect(runStart(segs, 2)).toBe(0)
  expect(runEnd(segs, 0)).toBe(3)
  expect(runStart(segs, 3)).toBe(3)
  expect(runEnd(segs, 3)).toBe(4)
  expect(runStart(segs, 4)).toBe(4)
})

const metrics = (t: number, cpu: number) =>
  ({ t, type: "metrics", metrics: { device: { cpu } } }) as unknown as RecordingEvent

describe("Telemetry", () => {
  test("state at a time and the metrics before it", () => {
    const events: RecordingEvent[] = [
      { t: 0, type: "info", info: { model: "Pixel" } },
      { t: 0, type: "network", network: { location: "pl" } },
      metrics(2000, 10),
      metrics(4000, 20),
      { t: 5000, type: "network", network: { location: "ua" } },
      metrics(70_000, 30),
    ]
    const tel = new Telemetry(events)
    expect(tel.at(4500).network?.location).toBe("pl")
    expect(tel.at(5000).network?.location).toBe("ua")
    expect(tel.at(4500).metrics?.device.cpu).toBe(20)
    expect(tel.at(4500).history.map((h) => h.t)).toEqual([2000, 4000])
    expect(tel.at(70_000).history.map((h) => h.t)).toEqual([70_000])
    expect(tel.at(1000).info?.model).toBe("Pixel")
  })
})

test("clock", () => {
  expect(clock(65_432)).toBe("01:05")
  expect(clock(3_725_004, true)).toBe("1:02:05.004")
})

const shaped = (file: string, start: number, width: number, height: number) => ({
  file,
  init: "i",
  key: true,
  start,
  duration: 1000,
  size: 1,
  width,
  height,
})

describe("rotation", () => {
  const changes = sizeChanges([
    shaped("a", 0, 720, 1600),
    shaped("b", 1000, 720, 1600),
    shaped("c", 5000, 1600, 720),
    shaped("d", 9000, 720, 1600),
  ])

  test("only a different size counts as a change", () => {
    expect(changes.map((c) => [c.t, c.dims.w])).toEqual([
      [0, 720],
      [5000, 1600],
      [9000, 720],
    ])
  })

  test("the turn runs for a third of a second and then ends", () => {
    expect(rotationAt(changes, 4000)).toBeNull()
    expect(rotationAt(changes, 5000)).toMatchObject({ from: { w: 720 }, to: { w: 1600 }, k: 0 })
    const mid = rotationAt(changes, 5160)
    expect(mid?.k).toBeGreaterThan(0.4)
    expect(mid?.k).toBeLessThan(0.6)
    expect(rotationAt(changes, 5400)).toBeNull()
    expect(rotationAt(changes, 9100)).toMatchObject({ from: { w: 1600 }, to: { w: 720 } })
  })
})

describe("markerRowLayout", () => {
  test("keeps well-spaced markers on a single row", () => {
    const out = markerRowLayout(
      [
        { id: "a", t: 10_000, label: "Start" },
        { id: "b", t: 90_000, label: "Checkout" },
        { id: "c", t: 180_000, label: "End" },
      ],
      200_000,
      960,
    )
    expect(out.rowCount).toBe(1)
    expect(out.rows).toEqual({ a: 0, b: 0, c: 0 })
  })

  test("stacks close or overlapping markers into separate rows without overlap", () => {
    const out = markerRowLayout(
      [
        { id: "a", t: 1_000, label: "Holtdroid (native) start" },
        { id: "b", t: 4_000, label: "Holtdroid (native) pass" },
        { id: "c", t: 6_000, label: "Holtdroid (native) check" },
      ],
      100_000,
      800,
    )
    expect(out.rowCount).toBe(3)
    expect(out.rows).toEqual({ a: 0, b: 1, c: 2 })
  })

  test("handles empty list and flipped end markers cleanly", () => {
    expect(markerRowLayout([], 60_000, 800)).toEqual({ rows: {}, rowCount: 1 })
    const out = markerRowLayout(
      [
        { id: "x", t: 55_000, label: "Long label one" },
        { id: "y", t: 57_000, label: "Long label two" },
      ],
      60_000,
      800,
    )
    expect(out.rowCount).toBe(2)
    expect(out.rows.x).not.toBe(out.rows.y)
  })
})
