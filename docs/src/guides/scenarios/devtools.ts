import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, tab: "devtools", devtools: "elements" },
  steps: [
    {
      target: "tab-devtools",
      action: "look",
      text: "DevTools is the tab next to the phone. It is Chrome's own developer tools, connected to the web pages inside the app. Holtdroid turns debugging on by itself; the APK stays as it is.",
    },
    {
      target: "dt-network",
      set: { devtools: "network" },
      text: "Open Network. Every request the web part of the app makes shows up here, with its status, size and time.",
    },
    {
      target: "req-cart",
      set: { request: "cart" },
      text: "A red line is a failed request. Click it to see what was sent and what came back.",
    },
    {
      target: "req-details",
      action: "look",
      text: "Headers, the response body and timing are all there. Copy them straight into the bug report: the server said the price doesn't match.",
    },
    {
      target: "dt-console",
      set: { devtools: "console" },
      text: "Console shows the page's messages and errors, the same ones a web developer sees in a desktop browser.",
    },
    {
      target: "console-error",
      action: "look",
      text: "A red line is an error in the page's code, with the file and line where it happened. That is usually the first thing a developer asks for.",
    },
    {
      target: "dt-elements",
      set: { devtools: "elements" },
      text: "Elements shows the page's HTML and styles. Pick an element to see why it looks the way it does.",
    },
    {
      target: "phone",
      action: "look",
      text: "Keep using the app while DevTools is open: new requests and messages appear as they happen.",
    },
  ],
} satisfies Scenario
