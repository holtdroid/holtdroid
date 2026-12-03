import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "w-clipboard",
      action: "look",
      text: "The Clipboard row in the Device panel connects your computer's clipboard with the device's. A click on the row turns sync on or off.",
    },
    {
      target: "w-clipboard",
      action: "click",
      set: { panel: "clipboard" },
      text: "Open the row with the chevron on its right to choose the direction.",
    },
    {
      target: "clip-both",
      action: "look",
      text: "Both ways: copy on either side, paste on the other. This is the default.",
    },
    {
      target: "clip-to",
      action: "look",
      text: "To the device only sends what you copy on the computer, so the device can't overwrite your clipboard.",
    },
    {
      target: "clip-from",
      action: "look",
      set: { panel: "none" },
      text: "From the device does the opposite: what the app copies, like a promo code or a link, lands in your clipboard.",
    },
    {
      target: "phone-search",
      type: { key: "phoneText", value: "PROMO-AUTUMN-2026" },
      text: "Copy a long test value on your computer, tap a field on the phone and press Ctrl+V or Cmd+V. No retyping long codes by hand.",
    },
    {
      target: "w-clipboard",
      action: "look",
      text: "Ctrl+V or Cmd+V on the screen always pastes, even with sync off. Sync matters for the other direction and for the app's own paste button.",
    },
  ],
} satisfies Scenario
