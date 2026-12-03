import type { Scenario } from "../types"

export default {
  initial: { sessions: 1, idleMinutes: 3 },
  steps: [
    {
      target: "devices",
      action: "click",
      set: { panel: "devices" },
      text: "The devices chip at the top right of the Apps page says how many devices are free. Click it to see every running device: yours first, then your colleagues'.",
    },
    {
      target: "slots",
      action: "look",
      text: "The bar shows the device pool, one tick per device: green ones run, blue ones are starting, amber ones are about to stop, grey ones are free. When none is free, a new launch waits in line.",
    },
    {
      target: "idle-timer",
      action: "look",
      text: "Each device is taken back when nobody touches it for a while, and in any case after a few hours. In the last minutes the badge turns amber and counts down.",
    },
    {
      target: "session-extend",
      set: { idleMinutes: 15 },
      text: "Going to a meeting? Press Extend: the idle countdown starts again from the top.",
    },
    {
      target: "session-open",
      set: { page: "session", panel: "none" },
      text: "Open takes you back to the device.",
    },
    {
      target: "phone",
      action: "look",
      text: "Using the device counts as activity: clicks and typing on the page, changing settings. A tab that is merely open does not.",
    },
    {
      target: "session-timer",
      action: "look",
      text: "The same countdown is in the session header, next to Extend.",
    },
    {
      target: "stop",
      set: { page: "home", sessions: 0 },
      text: "Done testing? Press Stop. The device goes back to the pool for the next person.",
    },
    {
      target: "launch",
      action: "look",
      text: "Your server may also limit how many devices one person runs at once. Over the limit, Launch says so; stop one of yours first.",
    },
  ],
} satisfies Scenario
