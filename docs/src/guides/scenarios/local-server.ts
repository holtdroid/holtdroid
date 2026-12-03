import type { Scenario } from "../types"

export default {
  initial: { page: "computers", sessions: 1, computerOnline: true, terminal: 4 },
  steps: [
    {
      target: "terminal",
      action: "look",
      set: { terminal: 6 },
      text: "Start your dev server on your computer as usual, for example Vite on port 5173.",
    },
    {
      target: "port-5173",
      action: "look",
      text: "The connected holtdroid client notices the new port, and the Computers page shows it.",
    },
    {
      target: "port-5173",
      set: { portPublished: true },
      text: "Click the port to publish it on your devices. In the default Dev servers mode the client does this by itself for programs like node or vite.",
    },
    {
      target: "nav-apps",
      set: { page: "home" },
      text: "Go back to your running device.",
    },
    {
      target: "dock-device",
      set: { page: "session", deviceTab: "app" },
      text: "Open its session from the dock.",
    },
    {
      target: "w-ssh",
      action: "click",
      set: { panel: "ssh" },
      text: "The SSH row on the App tab of the Device panel shows what your computer gives this device: ADB and the published ports.",
    },
    {
      target: "ssh-port-5173",
      action: "look",
      text: "Port 5173 is published: on the device it is localhost:5173, just like on your laptop.",
    },
    {
      target: "phone",
      action: "look",
      set: { panel: "none", phoneUrl: "dev" },
      text: "Open http://localhost:5173 on the phone, or point your app's WebView at it: the page comes from your computer, with hot reload.",
    },
  ],
} satisfies Scenario
