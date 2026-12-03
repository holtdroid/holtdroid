import { expect, test } from "bun:test"
import { defaultScreenPrefs } from "@/lib/screen-prefs"
import { alignedMaxSize, pickCodec, streamSettings } from "@/lib/stream-settings"

const phone = { screenWidth: 1080, screenHeight: 2340, refreshRate: 60 }
const qhd = { screenWidth: 1440, screenHeight: 3200, refreshRate: 120 }

test("a 1080p phone streams at 936p and 30 fps", () => {
  const s = streamSettings(defaultScreenPrefs, "p/1", phone)
  expect([s.quality, s.maxSize, s.maxFps, s.changed]).toEqual([936, 2016, 30, false])
  expect(s.qualities.map((q) => q.label)).toEqual(["Original (1080p)", "936p", "720p", "480p", "360p"])
  expect(s.rates.map((r) => r.label)).toEqual(["Original (60)", "45 fps", "30 fps", "15 fps"])
})

test("a QHD 120 Hz phone starts at 936p, tops out at 1080p and 60 fps", () => {
  const s = streamSettings(
    { ...defaultScreenPrefs, ...streamSettings(defaultScreenPrefs, "p/1", qhd).setFps(60) },
    "p/1",
    qhd,
  )
  expect([s.quality, s.maxSize, s.maxFps]).toEqual([936, 2064, 60])
  expect(s.qualities[0]?.label).toBe("1080p")
  expect(s.rates[0]?.label).toBe("60 fps")
})

test("720p on a tall phone limits the long side", () => {
  const prefs = { ...defaultScreenPrefs, ...streamSettings(defaultScreenPrefs, "p/1", phone).setQuality(720) }
  expect(streamSettings(prefs, "p/1", phone).maxSize).toBe(1552)
  expect(streamSettings(prefs, "p/2", phone).maxSize).toBe(2016)
})

test("a lower frame rate carries over to the next session, a higher one doesn't", () => {
  const low = { ...defaultScreenPrefs, ...streamSettings(defaultScreenPrefs, "p/1", phone).setFps(15) }
  expect(streamSettings(low, "p/2", phone).maxFps).toBe(15)
  const high = { ...low, ...streamSettings(low, "p/1", phone).setFps(60) }
  expect(streamSettings(high, "p/1", phone).maxFps).toBe(60)
  expect(streamSettings(high, "p/2", phone).maxFps).toBe(30)
})

test("the original size is a pick, and reset goes back to 936p", () => {
  const st = streamSettings(defaultScreenPrefs, "p/1", phone)
  const full = { ...defaultScreenPrefs, ...st.setQuality(1080) }
  const s = streamSettings(full, "p/1", phone)
  expect([s.quality, s.maxSize, s.changed]).toEqual([1080, 0, true])
  expect(streamSettings({ ...full, ...s.reset() }, "p/1", phone).quality).toBe(936)
})

test("a screen narrower than 936p streams at its own size", () => {
  const s = streamSettings(defaultScreenPrefs, "p/1", { screenWidth: 720, screenHeight: 1600, refreshRate: 60 })
  expect([s.quality, s.maxSize, s.changed]).toEqual([720, 0, false])
})

test("a slow display caps the default", () => {
  const s = streamSettings(defaultScreenPrefs, "p/1", { ...phone, refreshRate: 30 })
  expect([s.maxFps, s.rates.map((r) => r.value)]).toEqual([30, [30, 15]])
})

test("pickCodec falls back to the cheapest decodable codec", () => {
  expect(pickCodec("av1", ["h264", "av1"])).toBe("av1")
  expect(pickCodec("av1", ["h265"])).toBe("h265")
  expect(pickCodec("h265", undefined)).toBe("h265")
})

test("scaled streams have both sides in whole 16-pixel macroblocks", () => {
  const scrcpy = (maxSize: number, short: number, long: number) => [
    Math.min((Math.floor((maxSize * short) / long) + 4) & ~7, maxSize & ~7),
    maxSize & ~7,
  ]
  expect(scrcpy(alignedMaxSize(936, 1080, 1920), 1080, 1920)).toEqual([928, 1648])
  for (const [short, long] of [
    [1080, 1920],
    [1080, 2340],
    [1080, 2400],
    [1080, 2460],
    [1220, 2712],
    [1200, 1920],
    [1440, 3200],
  ] as const) {
    for (const q of [936, 720, 480, 360]) {
      const [w, h] = scrcpy(alignedMaxSize(q, short, long), short, long)
      expect([w! % 16, h! % 16, Math.abs(w! - q) <= 16]).toEqual([0, 0, true])
    }
  }
})
