import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "w-network",
      action: "look",
      text: "The Network row of the Device panel shows where the device goes online: the country and its public IP address.",
    },
    {
      target: "w-network",
      action: "click",
      set: { panel: "network" },
      text: "Open the row. VPN location lists every country this Holtdroid offers.",
    },
    {
      target: "vpn-nl",
      action: "look",
      text: "The current location is highlighted. All of the device's traffic, including DNS, goes through it.",
    },
    {
      target: "vpn-kz",
      set: { location: "kz", locationBusy: true },
      text: "Click another country. The switch happens on the fly: no restart, the app keeps running.",
    },
    {
      target: "vpn-kz",
      action: "look",
      set: { locationBusy: false },
      text: "A second later the device has a Kazakh IP address. Servers now see a user from Kazakhstan.",
    },
    {
      target: "phone-price",
      action: "look",
      set: { panel: "none" },
      text: "Pull to refresh in the app and check what changed: here the prices are now in tenge. This is how you test regional prices, content and restrictions.",
    },
    {
      target: "tab-devtools",
      set: { tab: "devtools", devtools: "network" },
      text: "To see what the server answered, open DevTools next to the phone.",
    },
    {
      target: "req-price",
      set: { request: "price" },
      text: "The prices request shows the region the server detected. Handy when you need to prove a bug is on the backend.",
    },
  ],
} satisfies Scenario
