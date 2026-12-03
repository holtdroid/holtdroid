import type { Scenario } from "../types"

export default {
  steps: [
    {
      target: "app-card",
      action: "look",
      text: "The Apps page lists every app Holtdroid knows about. One tile is one app with its newest build.",
    },
    {
      target: "launch",
      set: { dialog: "launch" },
      text: "Press the settings button next to Launch on the app you want to test. A dialog opens where you put the device together.",
    },
    {
      target: "provider-emulator",
      text: "At the top, Virtual device is Android in a container: any version, any screen, ready in about half a minute. Physical phone is a real phone over USB, for the hardware itself. Each shows how many are free.",
    },
    {
      target: "launch-preview",
      action: "look",
      text: "The preview on the right shows the phone you're putting together: its screen with the cutout, and every choice you make below.",
    },
    {
      target: "android-15",
      set: { android: "15" },
      text: "Pick the Android version. The newest one your app supports is already selected; choose an older one to check a bug a user reported on their phone.",
    },
    {
      target: "screen-pixel",
      action: "look",
      text: "Screen sets the phone model: its size, density and the notch. A small budget phone shows layout problems a big flagship hides.",
    },
    {
      target: "webview",
      action: "look",
      text: "WebView is the browser engine that shows web pages inside apps. The newest stable Chromium is preselected; Built-in keeps the one Android shipped with.",
    },
    {
      target: "launch-location-kz",
      set: { location: "kz" },
      text: "VPN location decides which country the device appears to be in. You can change it later too, without restarting.",
    },
    {
      target: "data-fresh",
      action: "look",
      text: "App data: Fresh install starts the app as if it was just downloaded. If you saved a session earlier, you can start from that save and skip signing in.",
    },
    {
      target: "record",
      set: { record: true, recording: true },
      text: "Tick Record from start if you want to watch the session later or attach it to a bug report.",
    },
    {
      target: "launch-submit",
      set: { dialog: "none", page: "session", start: "booting", sessions: 1 },
      text: "Press Launch. Holtdroid takes a free device and opens the session page.",
    },
    {
      target: "start-progress",
      action: "look",
      set: { start: "instrumenting" },
      text: "While it starts you see each stage: booting Android, installing the WebView and your APK, turning on debugging. Usually under a minute.",
    },
    {
      target: "state-badge",
      action: "look",
      set: { start: "ready" },
      text: "Ready: the app is open on the device. The badge next to the name always shows the device's state.",
    },
    {
      target: "phone",
      action: "look",
      text: "Use the phone right in the browser: click to tap, drag to swipe, type on your keyboard. The app is yours to test.",
    },
  ],
} satisfies Scenario
