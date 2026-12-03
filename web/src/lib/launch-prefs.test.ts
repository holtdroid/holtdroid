import { expect, test } from "bun:test"
import { refreshRateFor } from "./launch-prefs"

test.each([
  { rates: [30, 60], smooth: true, want: 60 },
  { rates: [30, 60], smooth: false, want: undefined },
  { rates: [60, 30], smooth: true, want: undefined },
  { rates: [60], smooth: true, want: undefined },
  { rates: undefined, smooth: true, want: undefined },
  { rates: [30, 90, 60], smooth: true, want: 90 },
])("refreshRateFor($rates, $smooth)", ({ rates, smooth, want }) => {
  expect(refreshRateFor(rates, smooth)).toBe(want)
})
