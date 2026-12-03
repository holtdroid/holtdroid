import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, deviceTab: "app" },
  steps: [
    {
      target: "w-device",
      action: "look",
      text: "Found a bug? The Device row on the App tab of the Device panel builds a bug report in one click.",
    },
    {
      target: "w-device",
      action: "click",
      set: { panel: "device" },
      text: "Open it: you see the model, Android version and build, the things a developer asks first.",
    },
    {
      target: "bugreport-bundle",
      set: { bundling: 45 },
      text: "Press Bundle. Holtdroid takes a screenshot and collects the logcat, the device and the app details.",
    },
    {
      target: "bugreport-bundle",
      action: "look",
      set: { bundling: 100, toast: "bundle" },
      text: "A few seconds later the zip is downloaded to your computer.",
    },
    {
      target: "toast",
      action: "look",
      text: "Attach the zip to the ticket. Nobody has to ask which phone, which Android or which build it was.",
    },
  ],
} satisfies Scenario
