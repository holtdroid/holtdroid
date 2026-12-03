import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "version-switcher",
      action: "look",
      text: "The header shows what runs here: the app and its build, and under them the device, Android, WebView and VPN country. Click the name to install another build of the same app.",
    },
    {
      target: "state-badge",
      action: "look",
      text: "The badge is the device's state. Ready means you can work; anything else means it is still starting or stopping.",
    },
    {
      target: "session-timer",
      action: "look",
      text: "The bar and the time count down to the moment the device is taken back if nobody uses it.",
    },
    {
      target: "extend",
      action: "look",
      text: "Extend restarts the countdown when you step away for a while and want to keep the device.",
    },
    {
      target: "stop",
      action: "look",
      text: "Stop ends the session and frees the device for others. Press it when you are done.",
    },
    {
      target: "device-panel",
      action: "look",
      text: "The Device panel on the left holds the device's controls in three tabs: Environment (network, location, battery, language, time, clipboard, display), Media (stream, microphone, camera, recording) and App (the app, the device, SSH).",
    },
    {
      target: "w-network",
      action: "click",
      set: { panel: "network" },
      text: "Each row shows a summary, and its chevron opens it in place. Here the Network row lets you switch the country or make the connection slow; a changed row is marked Changed.",
    },
    {
      target: "phone",
      action: "look",
      set: { panel: "none" },
      text: "In the middle is the device's screen. Click to tap, drag to swipe, and type with your own keyboard.",
    },
    {
      target: "stage-toolbar",
      action: "look",
      text: "The toolbar beside the screen has Back, Home and Recent apps, the notifications and quick settings, rotation, a screenshot, the keyboard mode, volume, power and Restart app.",
    },
    {
      target: "tab-devtools",
      action: "look",
      text: "On the right are the tools: DevTools for the app's web pages, WebSockets, logs, files, a terminal and design checks.",
    },
    {
      target: "tab-logcat",
      set: { tab: "logcat" },
      text: "Switch tabs at any time; each keeps its state, so nothing is lost when you come back.",
    },
  ],
} satisfies Scenario
