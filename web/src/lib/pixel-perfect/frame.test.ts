import { describe, expect, test } from "bun:test"
import {
  barsFor,
  clampMark,
  contentBox,
  cropAround,
  fitBox,
  gapsOf,
  markAt,
  markHandle,
  placeReference,
  resizeMark,
  rulerEnd,
  rulerLabel,
} from "@/lib/pixel-perfect/frame"

describe("contentBox", () => {
  test.each([
    [
      { top: 0, right: 0, bottom: 0, left: 0 },
      { x: 0, y: 0, w: 1080, h: 2400 },
    ],
    [
      { top: 136, right: 0, bottom: 63, left: 0 },
      { x: 0, y: 136, w: 1080, h: 2201 },
    ],
    [
      { top: 3000, right: 0, bottom: 0, left: 0 },
      { x: 0, y: 2399, w: 1080, h: 1 },
    ],
  ])("%o", (padding, want) => {
    expect(contentBox({ w: 1080, h: 2400 }, padding)).toEqual(want)
  })
})

describe("fitBox", () => {
  const area = { x: 0, y: 100, w: 1080, h: 2000 }
  test("a narrower mockup is centred across", () => {
    expect(fitBox(area, { w: 360, h: 800 }, "contain")).toEqual({ x: 90, y: 100, w: 900, h: 2000 })
  })
  test("a wider mockup is centred down", () => {
    expect(fitBox(area, { w: 1080, h: 1000 }, "contain")).toEqual({ x: 0, y: 600, w: 1080, h: 1000 })
  })
  test("width fills it from the top", () => {
    expect(fitBox(area, { w: 360, h: 1600 }, "width")).toEqual({ x: 0, y: 100, w: 1080, h: 4800 })
  })
})

describe("marks", () => {
  test("clampMark keeps it inside and whole", () => {
    expect(clampMark({ x: 1070.4, y: -5, w: 30, h: 0.2 }, { w: 1080, h: 2400 })).toEqual({ x: 1050, y: 0, w: 30, h: 1 })
  })
  test("markAt finds the topmost", () => {
    const marks = [
      { x: 0, y: 0, w: 100, h: 100 },
      { x: 50, y: 50, w: 100, h: 100 },
    ]
    expect(markAt(marks, 60, 60)).toBe(1)
    expect(markAt(marks, 10, 10)).toBe(0)
    expect(markAt(marks, 300, 300)).toBe(-1)
  })
  test("cropAround adds context inside the frame", () => {
    expect(cropAround({ x: 2, y: 10, w: 40, h: 8 }, { w: 100, h: 100 })).toEqual({ x: 0, y: 0, w: 52, h: 28 })
  })
})

describe("barsFor", () => {
  const bars = {
    displays: [
      { id: 14, width: 720, height: 1280, top: 0, right: 0, bottom: 0, left: 0 },
      { id: 0, width: 1080, height: 1920, top: 72, right: 0, bottom: 72, left: 0 },
    ],
  }
  test("the display of the frame's shape, scaled to it", () => {
    expect(barsFor({ displays: [bars.displays[1]!] }, { w: 540, h: 960 })).toEqual({
      top: 36,
      right: 0,
      bottom: 36,
      left: 0,
    })
  })
  test("the default display when two have that shape", () => {
    expect(barsFor(bars, { w: 1080, h: 1920 })?.top).toBe(72)
  })
  test("none of that shape", () => {
    expect(barsFor(bars, { w: 1080, h: 2400 })).toBeNull()
  })
})

describe("gaps", () => {
  const area = { x: 0, y: 100, w: 1080, h: 2000 }
  test("a narrow mockup leaves both sides", () => {
    const image = placeReference(
      { w: 360, h: 800 },
      { w: 1080, h: 2200 },
      { top: 100, right: 0, bottom: 100, left: 0 },
      "contain",
    )
    expect(image).toEqual({ x: 90, y: 100, w: 900, h: 2000 })
    expect(gapsOf(area, image)).toEqual([
      { x: 0, y: 100, w: 90, h: 2000 },
      { x: 990, y: 100, w: 90, h: 2000 },
    ])
  })
  test("a short mockup fitted to the width leaves the bottom", () => {
    expect(gapsOf(area, { x: 0, y: 100, w: 1080, h: 1500 })).toEqual([{ x: 0, y: 1600, w: 1080, h: 500 }])
  })
  test("a mockup past the area leaves nothing", () => {
    expect(gapsOf(area, { x: 0, y: 100, w: 1080, h: 4800 })).toEqual([])
  })
})

describe("ruler", () => {
  const size = { w: 1080, h: 2400 }
  test("ends on pixel boundaries inside the frame", () => {
    expect(rulerEnd({ x: 10, y: 10 }, 40.6, -5, size, false)).toEqual({ x: 41, y: 0 })
  })
  test("shift keeps it on the longer axis", () => {
    expect(rulerEnd({ x: 10, y: 10 }, 50, 22, size, true)).toEqual({ x: 50, y: 10 })
    expect(rulerEnd({ x: 10, y: 10 }, 15, 90, size, true)).toEqual({ x: 10, y: 90 })
  })
  test.each([
    [{ x: 0, y: 0 }, { x: 48, y: 0 }, 3, "48 px · 16 dp"],
    [{ x: 0, y: 0 }, { x: 30, y: 40 }, null, "30 × 40 px · ↗ 50"],
    [{ x: 0, y: 0 }, { x: 30, y: 40 }, 2.625, "30 × 40 px · ↗ 50 · 11.4 × 15.2 dp"],
  ])("%o to %o", (a, b, density, want) => {
    expect(rulerLabel(a, b, density)).toBe(want)
  })
})

describe("mark handles", () => {
  const m = { x: 100, y: 100, w: 200, h: 50 }
  test.each([
    [100, 100, "nw"],
    [300, 150, "se"],
    [200, 101, "n"],
    [299, 120, "e"],
    [102, 149, "sw"],
    [200, 125, null],
    [400, 125, null],
  ])("%d, %d", (x, y, want) => {
    expect(markHandle(m, x, y, 4)).toBe(want as ReturnType<typeof markHandle>)
  })
  test("resizing a side keeps the others", () => {
    expect(resizeMark(m, "w", 80, 0)).toEqual({ x: 80, y: 100, w: 220, h: 50 })
    expect(resizeMark(m, "s", 0, 200)).toEqual({ x: 100, y: 100, w: 200, h: 100 })
  })
  test("dragging past the opposite side flips it", () => {
    expect(resizeMark(m, "ne", 50, 160)).toEqual({ x: 50, y: 150, w: 50, h: 10 })
  })
})
