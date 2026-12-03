import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, deviceTab: "app" },
  steps: [
    {
      target: "tab-deep-link",
      action: "click",
      set: { tab: "deep-link" },
      text: "Open the Deep link tab on the right to send links straight to the app, no adb commands needed.",
    },
    {
      target: "deeplink",
      type: { key: "deeplink", value: "pinecone://product/cedar-cone" },
      text: "A deep link is an address that opens a specific screen inside the app. Type one, like the links in your push notifications or emails.",
    },
    {
      target: "deeplink-open",
      text: "Open sends it to the device, as if the user tapped the link. Links you opened are remembered in your browser for next time.",
    },
    {
      target: "w-app",
      action: "click",
      set: { panel: "app" },
      text: "Open the App row on the App tab of the Device panel for permissions and app actions.",
    },
    {
      target: "perm-camera",
      set: { cameraGranted: true },
      text: "Permissions: click one to grant it without going through the system dialog.",
    },
    {
      target: "perm-notifications",
      set: { notificationsGranted: false },
      text: "Click again to revoke. Handy to check what the app does when the user said “no”.",
    },
    {
      target: "app-stop",
      set: { appRunning: false },
      text: "Force stop kills the app, like swiping it away and more. The device stays on.",
    },
    {
      target: "app-restart",
      set: { appRunning: true },
      text: "Restart app starts it again, from a cold start.",
    },
    {
      target: "app-clear",
      set: { dataCleared: true },
      text: "Clear data wipes everything the app stored and starts it again, as after a fresh install, without reinstalling.",
    },
    {
      target: "phone",
      action: "look",
      set: { panel: "none" },
      text: "The app is back on its welcome screen. Now you can test onboarding again in seconds.",
    },
  ],
} satisfies Scenario
