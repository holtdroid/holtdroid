import type { Scenario } from "../types"

export default {
  steps: [
    {
      target: "quick-launch",
      action: "look",
      text: "Launch on every app tile is a quick launch: it starts a device right away, without the launch dialog.",
    },
    {
      target: "quick-launch",
      action: "hover",
      set: { panel: "quick" },
      text: "Hover it to see how it will launch. The line under the button and the top of the menu show the device it uses: the provider and settings of your last launch.",
    },
    {
      target: "quick-fresh",
      action: "look",
      text: "Fresh install starts the app as if it was just downloaded, with nothing saved.",
    },
    {
      target: "quick-data",
      action: "look",
      text: "With app data starts from your newest save of this app: you are already signed in and past the onboarding.",
    },
    {
      target: "quick-cache",
      action: "look",
      text: "With app data and cache also brings back the cache, so images and pages load as on a phone that has been in use.",
    },
    {
      target: "quick-data",
      set: { panel: "none", page: "session", sessions: 1, appData: "saved", start: "restoring" },
      text: "Pick one and the device starts at once. Your choice is remembered, so next time a plain click on Launch does the same.",
    },
    {
      target: "start-progress",
      action: "look",
      set: { start: "ready" },
      text: "The start looks the same as a normal launch, with one more stage: restoring the app data.",
    },
    {
      target: "phone",
      action: "look",
      text: "Ready: the app opens where you left it last time.",
    },
  ],
} satisfies Scenario
