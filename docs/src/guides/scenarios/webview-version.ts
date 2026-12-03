import type { Scenario } from "../types"

export default {
  steps: [
    {
      target: "launch",
      set: { dialog: "launch" },
      text: "The WebView version is chosen at launch. Press the settings button next to Launch on the app.",
    },
    {
      target: "provider-emulator",
      action: "look",
      text: "WebView choices exist only for a virtual device. Keep Virtual device selected at the top of the dialog.",
    },
    {
      target: "android-14",
      set: { android: "14" },
      text: "Pick the Android version first: the list of WebViews shows only builds that work on it.",
    },
    {
      target: "webview",
      action: "look",
      text: "WebView is the engine that draws web pages inside apps. Many bugs depend on its version, not on Android's. The newest stable Chromium is preselected.",
    },
    {
      target: "webview",
      action: "look",
      set: { webview: "builtin" },
      text: "A user on an old phone? Pick Built-in: the WebView that came with this Android image, never updated. Beta shows what users get in a few weeks.",
    },
    {
      target: "launch-submit",
      set: { dialog: "none", page: "session", start: "installing", sessions: 1 },
      text: "Press Launch. A chosen Chromium build is installed before the app starts, which adds a few seconds.",
    },
    {
      target: "start-progress",
      action: "look",
      set: { start: "ready", deviceTab: "app" },
      text: "The progress shows each stage. With a Chromium build there is an extra one: Installing WebView and the APK.",
    },
    {
      target: "w-device",
      action: "click",
      set: { panel: "device" },
      text: "The WebView can also be switched during the session. Open the Device row on the App tab of the Device panel.",
    },
    {
      target: "webview-stable",
      set: { webview: "stable" },
      text: "Under WebView provider, pick another one. Apps load it after they restart, so restart the app afterwards.",
    },
    {
      target: "version-switcher",
      action: "look",
      set: { panel: "none" },
      text: "The session header shows which WebView is in use. To compare two versions side by side, start one session for each.",
    },
  ],
} satisfies Scenario
