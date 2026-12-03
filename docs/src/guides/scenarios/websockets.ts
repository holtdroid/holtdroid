import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, tab: "devtools" },
  steps: [
    {
      target: "tab-mitm",
      set: { tab: "mitm" },
      text: "Open the MITM tab and its WebSockets view. A WebSocket is a connection that stays open, so the server can push updates: prices, chat messages, order status.",
    },
    {
      target: "frame-hello",
      action: "look",
      text: "Each line is one message. A green arrow up is what the app sent, a red arrow down is what the server sent back.",
    },
    {
      target: "frame-price",
      set: { socket: "price" },
      text: "Click a message to read it in full.",
    },
    {
      target: "frame-details",
      action: "look",
      text: "The data is laid out readably below the list. Here the server sent the price of an item.",
    },
    {
      target: "frame-order",
      set: { socket: "order" },
      text: "Looking for a bug? Find the message right before things went wrong.",
    },
    {
      target: "frame-details",
      action: "look",
      text: "The order failed with out_of_stock: the app got the error, but never showed it to the user. That is a bug report with proof.",
    },
    {
      target: "tab-mitm",
      action: "look",
      text: "The tab works without DevTools open, sees the whole app, not only its WebViews, and keeps the traffic since the session started, even if you reload the portal page.",
    },
  ],
} satisfies Scenario
