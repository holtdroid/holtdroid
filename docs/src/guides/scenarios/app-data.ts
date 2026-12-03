import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, deviceTab: "app" },
  steps: [
    {
      target: "w-app",
      action: "click",
      set: { panel: "app" },
      text: "You've signed in and clicked through onboarding. Open the App row on the App tab of the Device panel for the app's actions.",
    },
    {
      target: "app-save",
      set: { panel: "none", toast: "saved" },
      text: "Save app data copies the app's private storage: logins, settings, databases, WebView cookies. The app is stopped while it's copied and started again.",
    },
    {
      target: "stop",
      set: { toast: "none", start: "stopping" },
      text: "Stop saves the data too, so usually you don't need the button at all: just stop the session when you're done.",
    },
    {
      target: "stop",
      action: "look",
      set: { page: "home", sessions: 0, start: "ready" },
      text: "Stop waits for the save to finish, then gives the device back. A big save makes stopping a bit slower.",
    },
    {
      target: "launch",
      set: { dialog: "launch" },
      text: "Next time, launch the same app as usual.",
    },
    {
      target: "data-fresh",
      action: "look",
      text: "Scroll down to the App data section. Fresh install is picked unless you choose a save.",
    },
    {
      target: "data-saved",
      set: { appData: "saved" },
      text: "Your saves are listed newest first, with the build they came from. Pick one instead of Fresh install.",
    },
    {
      target: "data-cache",
      set: { cache: true },
      text: "Also restore the cache brings back cached files too, when the save has them. Without it the app rebuilds its cache on its own.",
    },
    {
      target: "launch-submit",
      set: { dialog: "none", page: "session", start: "restoring", sessions: 1 },
      text: "Launch. The app is installed fresh, and the saved data is put back before it starts.",
    },
    {
      target: "start-progress",
      action: "look",
      set: { start: "ready" },
      text: "An extra step, Restoring app data, appears in the progress list.",
    },
    {
      target: "phone",
      action: "look",
      text: "The app opens where you left it: already signed in, onboarding done.",
    },
  ],
} satisfies Scenario
