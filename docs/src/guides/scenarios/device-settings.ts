import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "w-display",
      action: "click",
      set: { panel: "display" },
      text: "Display settings are in the Display row of the Device panel: open it for brightness, font size and the theme.",
    },
    {
      target: "display-dark",
      set: { dark: true },
      text: "Turn on Dark theme. Apps that follow the system theme switch right away.",
    },
    {
      target: "phone",
      action: "look",
      set: { panel: "none" },
      text: "Look for text that disappears on a dark background, white images with hard edges and colours that were hard-coded.",
    },
    {
      target: "w-language",
      action: "click",
      set: { panel: "language" },
      text: "The Language row sets the system language and the keyboard layouts.",
    },
    {
      target: "lang-uk",
      set: { locale: "uk" },
      text: "Pick a language. Android switches without a reboot, and the app is shown in that language.",
    },
    {
      target: "phone",
      action: "look",
      set: { panel: "none" },
      text: "Check for missing translations, cut-off long words and dates in the wrong format. German is good for long words.",
    },
    {
      target: "w-time",
      action: "click",
      set: { panel: "time" },
      text: "The Time row changes the time zone, and on real phones the clock itself.",
    },
    {
      target: "tz-almaty",
      set: { timeZone: "almaty" },
      text: "A virtual device shares the server's clock, so pick a time zone instead: the phone's clock jumps to Almaty time. Check that “today”, delivery slots and dates follow it. On a real phone the clock itself can be moved too, to test an expiring promo.",
    },
    {
      target: "w-battery",
      action: "click",
      set: { panel: "battery" },
      text: "The Battery row pretends the battery is low, charging or in saver mode.",
    },
    {
      target: "battery-presets",
      set: { battery: 5 },
      text: "Pick 5%. Android shows the low battery warning over the app, the way users see it.",
    },
    {
      target: "battery-saver",
      set: { saver: true },
      text: "Battery saver limits background work and animations. Check that sync and notifications still arrive.",
    },
    {
      target: "device-panel",
      action: "look",
      set: { panel: "none" },
      text: "Every changed row is marked Changed, and a tab with changes gets a dot, so you can see at a glance what differs from a normal phone.",
    },
  ],
} satisfies Scenario
