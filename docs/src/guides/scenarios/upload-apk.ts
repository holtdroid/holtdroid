import type { Scenario } from "../types"

export default {
  steps: [
    {
      target: "upload",
      set: { dialog: "upload" },
      text: "Got an APK that isn't in the list yet, say a build from your own machine? Press the Upload APK tile, the first one among the apps.",
    },
    {
      target: "upload-drop",
      set: { uploadFile: true },
      text: "Drop the .apk file here or click to choose it. You can also drop it straight onto the list of apps.",
    },
    {
      target: "upload-visibility",
      action: "look",
      text: "Who can see it: Everyone, or Only me. A private build is visible only to you and the admins.",
    },
    {
      target: "upload-temporary",
      action: "look",
      text: "Temporary is on by default: the build deletes itself after a while without launches. Untick it for a build you want to keep.",
    },
    {
      target: "upload-note",
      type: { key: "uploadNote", value: "New checkout, please test payments" },
      text: "Add a note so others know what this build is for. A changelog fits in the field below.",
    },
    {
      target: "upload-submit",
      set: { uploadProgress: 60 },
      text: "Press Upload and wait for the bar to fill.",
    },
    {
      target: "app-card",
      action: "look",
      set: { dialog: "none", uploadProgress: 0, uploaded: true, toast: "uploaded" },
      text: "Done: the build becomes the newest one on its app's tile. Holtdroid reads the package name and version from the APK itself.",
    },
    {
      target: "launch",
      set: { toast: "none", dialog: "launch" },
      text: "Right after the upload the launch dialog opens, so you can try the build straight away.",
    },
  ],
} satisfies Scenario
