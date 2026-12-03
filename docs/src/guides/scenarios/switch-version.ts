import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "version-switcher",
      set: { panel: "versions" },
      text: "Click the app's name and icon in the session header. It opens Switch version.",
    },
    {
      target: "build-2.5.0-rc1",
      action: "look",
      text: "Every build with the same application ID is listed, from every source, with its branch, uploader and age.",
    },
    {
      target: "keep-data",
      action: "look",
      text: "Keep app data is on by default: the build is installed over the current one, so you see how the app's storage migrates, up or down.",
    },
    {
      target: "build-2.3.1",
      set: { panel: "none", version: "2.3.1", toast: "installing" },
      text: "Pick the build you need, for example the one in production, to check whether a bug was already there.",
    },
    {
      target: "toast",
      action: "look",
      set: { toast: "installed" },
      text: "The same device installs it: no new launch, no new device, the settings you changed stay.",
    },
    {
      target: "version-switcher",
      action: "look",
      text: "The header now shows 2.3.1. Switch back the same way when you're done.",
    },
  ],
} satisfies Scenario
