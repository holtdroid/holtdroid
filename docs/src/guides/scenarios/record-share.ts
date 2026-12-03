import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, recording: true, recTime: 74, deviceTab: "media" },
  steps: [
    {
      target: "w-recording",
      action: "look",
      text: "The Recording row on the Media tab of the Device panel shows that the server is recording this session and for how long; so does the clock in the header.",
    },
    {
      target: "w-recording",
      set: { markers: 1 },
      text: "Something went wrong? Click the row, or the clock in the header: a marker is pinned at this moment, so you find it later without watching everything.",
    },
    {
      target: "w-recording",
      action: "click",
      set: { panel: "recording" },
      text: "Open the row with its chevron for the rest: how long it has run, how big it is, and buttons to share, keep or open the recording.",
    },
    {
      target: "rec-mark",
      set: { markers: 2 },
      text: "Mark this moment does the same as a click on the row. Put a marker on every step that matters for the bug.",
    },
    {
      target: "nav-recordings",
      set: { page: "recordings", panel: "none" },
      text: "Recordings in the dock lists your recordings, newest first. A recording still in progress can be watched while it grows.",
    },
    {
      target: "recording-row",
      set: { page: "recording", recTime: 0 },
      text: "Open the recording. It looks like the session page: the state at the playhead on the left, the screen in the middle, the tools on the right and a timeline underneath.",
    },
    {
      target: "rec-play",
      set: { recPlaying: true, recTime: 62 },
      text: "Play it like a video. Logcat and the network move along with the picture, so you see what the app did at each moment.",
    },
    {
      target: "rec-marker-1",
      set: { recPlaying: false, recTime: 121 },
      text: "Click a marker to jump straight to the moment you pinned.",
    },
    {
      target: "rec-tab-network",
      set: { recTab: "network" },
      text: "The Network tab shows the WebView's requests up to this moment. The failed one is red: often that's the cause of the bug.",
    },
    {
      target: "rec-share",
      set: { toast: "rec-link" },
      text: "Share makes a public link to this moment and copies it. Paste it into the ticket: the developer opens this exact moment, even without an account.",
    },
  ],
} satisfies Scenario
