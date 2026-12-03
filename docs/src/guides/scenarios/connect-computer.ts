import type { Scenario } from "../types"

export default {
  initial: { sessions: 1 },
  steps: [
    {
      target: "nav-computers",
      set: { page: "computers" },
      text: "Open Computers: the laptop button in the dock at the bottom.",
    },
    {
      target: "connect-card",
      action: "look",
      text: "The portal gives you a command for your terminal. It works once and only for ten minutes.",
    },
    {
      target: "connect-copy",
      set: { toast: "copied" },
      text: "Copy the command.",
    },
    {
      target: "terminal",
      action: "look",
      set: { terminal: 1, toast: "none" },
      text: "Paste it into a terminal on your Mac or Linux machine (on Windows, in WSL) and press Enter.",
    },
    {
      target: "terminal",
      action: "look",
      set: { terminal: 2, computerOnline: true },
      text: "The script downloads the holtdroid client, checks it and connects. No SSH keys to set up.",
    },
    {
      target: "computer-card",
      action: "look",
      text: "Your computer appears on the page as online, with the address of each running device's ADB.",
    },
    {
      target: "terminal",
      action: "look",
      set: { terminal: 4 },
      text: "If adb is installed, the device is already there: adb devices lists it, and Android Studio sees it too.",
    },
    {
      target: "nav-computers",
      action: "look",
      text: "The green number on the laptop button shows how many of your computers are connected right now.",
    },
  ],
} satisfies Scenario
