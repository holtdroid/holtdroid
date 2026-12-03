import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, tab: "devtools", recording: true },
  steps: [
    {
      target: "tab-pixel-perfect",
      set: { tab: "pixel-perfect" },
      text: "Open the Pixel perfect tab. It takes a picture of the phone screen every second and lays the designer's mockup over it.",
    },
    {
      target: "pp-drop",
      action: "look",
      set: { ppReference: true },
      text: "Add the mockup: paste it with Cmd+V, drop a file or pick one you added before. From Figma, Copy as SVG stays sharp at any size.",
    },
    {
      target: "pp-ref",
      action: "look",
      text: "The mockup is now a reference. It belongs to you, not to this session, so it is there next time too.",
    },
    {
      target: "pp-view",
      action: "look",
      text: "Here the shop screen is under the mockup (shown pink). It is fitted without stretching between the status and navigation bars, which are hatched blue.",
    },
    {
      target: "pp-padding",
      action: "look",
      text: "Padding comes from the phone's system bars. Change any edge; the link keeps left and right equal. Where the mockup doesn't reach, violet hatching shows.",
    },
    {
      target: "pp-opacity",
      action: "look",
      set: { ppOpacity: 35 },
      text: "Opacity sets how strongly the mockup shows. Lower it to see the app, raise it to see the design.",
    },
    {
      target: "pp-blend",
      set: { ppBlend: "difference" },
      text: "Switch the blend to Difference for a quick check by eye.",
    },
    {
      target: "pp-view",
      action: "look",
      text: "Matching pixels turn black and only what is off glows: here the divider the app lacks, the price in another shade and the edges of the shifted Buy button.",
    },
    {
      target: "pp-pause",
      set: { ppPaused: true, ppBlend: "normal" },
      text: "Pause keeps the current picture, so a toast or an animation doesn't slip away while you mark what you found.",
    },
    {
      target: "pp-view",
      action: "look",
      set: { ppMarks: 1 },
      text: "Drag over the Buy button to mark it. The cursor shows what a drag does: move inside a mark, resize on its edges and corners.",
    },
    {
      target: "pp-mark-0",
      action: "look",
      set: { ppMarks: 3 },
      text: "Mark the price and the missing divider the same way. Delete removes the selected mark, the arrow keys nudge it by a pixel.",
    },
    {
      target: "pp-marks",
      action: "look",
      text: "Each mark is numbered and listed with a note of what is wrong. The notes go into the export and the recording.",
    },
    {
      target: "pp-ruler-btn",
      set: { ppRuler: true },
      text: "Turn on the ruler (R) and drag from the mockup's button edge to the app's. Shift keeps the line straight.",
    },
    {
      target: "pp-ruler",
      action: "look",
      text: "The ruler snaps to pixels: the button is 4 px lower, 1.3 dp on this phone. That number goes into the note.",
    },
    {
      target: "pp-zoom",
      action: "look",
      text: "Cmd + wheel zooms around the pointer down to single pixels, Space + drag pans, and G shows the pixel grid from 600%.",
    },
    {
      target: "pp-save",
      set: { ppSaved: 1 },
      text: "The session is recording, so Save to recording keeps this comparison, with its marks, at this moment of the recording.",
    },
    {
      target: "pp-export",
      set: { ppExport: true },
      text: "Export draws everything into one large picture to attach to the task.",
    },
    {
      target: "pp-sheet",
      action: "look",
      text: "Rows of four: the device, the mockup, the difference and the inverted mockup; the mockup over the device at 25–100%; the difference at the same steps; then each mark magnified with its pixel grid.",
    },
    {
      target: "nav-recordings",
      set: { page: "recordings", ppExport: false },
      text: "Later, anyone you share the recording with can see the saved comparison. Open Recordings.",
    },
    {
      target: "recording-row",
      set: { page: "recording", recTab: "pixel-perfect" },
      text: "Open the recording and its Pixel perfect tab.",
    },
    {
      target: "rec-pp-card-0",
      set: { ppFrame: true },
      text: "Saved comparisons lie here as a stack of cards. Open one: playback jumps to its moment.",
    },
    {
      target: "rec-pp-frame",
      action: "look",
      text: "It looks the same as in the session, with opacity, blend, zoom, the ruler and the loupe, but nothing can be moved.",
    },
    {
      target: "rec-pp-image",
      action: "look",
      text: "Save as image exports the same large picture as in the session.",
    },
  ],
} satisfies Scenario
