import { expect, test } from "bun:test"
import { diffTargets, type TargetChange } from "@/lib/devtools-targets"

test.each<[string[], string[], TargetChange | null]>([
  [[], [], null],
  [["a"], ["a"], null],
  [["a", "b"], ["b", "a"], null],
  [[], ["a"], "added"],
  [["a"], ["a", "b"], "added"],
  [["a"], [], "removed"],
  [["a", "b"], ["a"], "removed"],
  [["a"], ["b"], "added"],
  [["a"], ["b", "c"], "added"],
  [["a", "b"], ["c"], "removed"],
])("diffTargets(%j, %j) -> %j", (prev, next, want) => {
  expect(diffTargets(new Set(prev), new Set(next))).toBe(want)
})
