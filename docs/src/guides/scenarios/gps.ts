import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "w-gps",
      action: "look",
      text: "The Location row of the Device panel shows where the device thinks it is. By default it follows the VPN country.",
    },
    {
      target: "w-gps",
      action: "click",
      set: { panel: "gps" },
      text: "Open the row. It has a map with a blue dot: that's the device.",
    },
    {
      target: "gps-map",
      action: "look",
      text: "Click anywhere on the map or drag the dot to move the device there.",
    },
    {
      target: "gps-places",
      set: { geo: "almaty" },
      text: "Or paste exact coordinates, for example from Google Maps, and press Enter. Here the device jumps to Almaty.",
    },
    {
      target: "phone",
      action: "look",
      text: "The app gets the new location from Android, just like from a real GPS: here the delivery address changed to Almaty.",
    },
    {
      target: "gps-follow",
      action: "look",
      text: "Follow the VPN is now off: the location is set by hand for this session. Turn it back on to match the VPN country again.",
    },
    {
      target: "gps-route",
      set: { route: true },
      text: "Route moves the device along a path at walking or driving speed. Use it for delivery tracking, maps and fitness apps.",
    },
    {
      target: "w-gps",
      action: "look",
      set: { panel: "none" },
      text: "The row now says Driving. Reset in the row brings the location back to normal.",
    },
  ],
} satisfies Scenario
