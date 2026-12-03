import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "w-network",
      action: "click",
      set: { panel: "network" },
      text: "Network settings live in the Network row of the Device panel. Open it.",
    },
    {
      target: "net-conditions",
      set: { panel: "none", dialog: "network" },
      text: "Network conditions make the connection worse on purpose: slower, with delays and lost packets, like a real mobile network. This row opens the network picker over the session.",
    },
    {
      target: "net-hspa",
      set: { network: "hspa" },
      text: "On the Networks tab, pick 3G. Each network shows its delay, speed and loss next to a short description.",
    },
    {
      target: "phone",
      action: "look",
      text: "Now watch the app: prices load late, placeholders hang longer. Check that it shows loaders instead of a blank screen and doesn't give up too early.",
    },
    {
      target: "net-subway",
      set: { network: "subway" },
      text: "Scenarios change the network over time. On the Scenarios tab, Subway is 4G at stations, 3G between them and tunnels with no signal at all; its strip marks the step running now.",
    },
    {
      target: "phone-buy",
      action: "look",
      set: { dialog: "none" },
      text: "Try to buy something while the signal drops. A good app retries or explains what happened; a bad one charges twice or freezes.",
    },
    {
      target: "w-network",
      action: "click",
      set: { panel: "network" },
      text: "Back in the Network row, the tiles switch the connections themselves.",
    },
    {
      target: "airplane",
      action: "look",
      set: { panel: "none", dialog: "network" },
      text: "Airplane mode, Wi-Fi and Mobile data switch the network off completely, so Android itself says there is no connection.",
    },
    {
      target: "net-full",
      set: { network: "full", dialog: "network" },
      text: "No emulation in the picker's header brings the normal connection back. Until then the Network row stays marked as changed, so you won't forget it's on.",
    },
  ],
} satisfies Scenario
