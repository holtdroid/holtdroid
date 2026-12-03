import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "phone-buy",
      set: { crashed: true, toast: "crash" },
      text: "You tap Buy and the app closes with “keeps stopping”. That's a crash.",
    },
    {
      target: "toast",
      action: "look",
      text: "Holtdroid notices it and shows the first lines of the error right away, so you don't have to dig for them.",
    },
    {
      target: "toast-action",
      set: { toast: "none", tab: "logcat" },
      text: "Logcat opens the device's log. Logcat is Android's own log, where apps and the system write what they do.",
    },
    {
      target: "log-exception",
      action: "look",
      text: "Red lines are errors. The exception and the lines under it point to the exact place in the code: copy them into the bug report.",
    },
    {
      target: "log-scope",
      set: { logScope: "all" },
      text: "This app shows only your app's lines. Everything adds the whole device, if you suspect the system.",
    },
    {
      target: "log-level",
      set: { logLevel: "error" },
      text: "Filter by level to keep only errors, or by text to find a tag or a message.",
    },
    {
      target: "log-download",
      set: { deviceTab: "app" },
      text: "Download saves exactly what is shown, ready to attach to the ticket.",
    },
    {
      target: "w-app",
      action: "click",
      set: { panel: "app" },
      text: "After a crash the app stays closed and the device stays on: a card over the screen says so, with Reopen. The App row on the App tab has the same and more.",
    },
    {
      target: "app-restart",
      set: { panel: "none", crashed: false },
      text: "Restart app starts it again. The log keeps the crash, so you can still read it.",
    },
  ],
} satisfies Scenario
