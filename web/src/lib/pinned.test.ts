import { expect, test } from "bun:test"
import { pinnedFirst } from "@/lib/pinned"

test("pinned apps come first and otherwise keep their order", () => {
  const groups = [{ pkg: "a" }, { pkg: "b" }, {}, { pkg: "c" }, { pkg: "d" }]
  const pinned = new Set(["c", "b"])
  expect(pinnedFirst(groups, (p) => pinned.has(p)).map((g) => g.pkg)).toEqual(["b", "c", "a", undefined, "d"])
})

test("pinned apps respect explicit pinOrder before unordered pins", () => {
  const groups = [
    { pkg: "melbet" },
    { pkg: "bcgame" },
    { pkg: "chrome" },
    { pkg: "beta" },
    { pkg: "wv" },
    { pkg: "other" },
  ]
  const meta = new Map([
    ["chrome", { pinned: true, pinOrder: 1 }],
    ["beta", { pinned: true, pinOrder: 2 }],
    ["bcgame", { pinned: true, pinOrder: 3 }],
    ["melbet", { pinned: true, pinOrder: 4 }],
    ["wv", { pinned: true }],
  ])
  expect(pinnedFirst(groups, (p) => meta.get(p)).map((g) => g.pkg)).toEqual([
    "chrome",
    "beta",
    "bcgame",
    "melbet",
    "wv",
    "other",
  ])
})
