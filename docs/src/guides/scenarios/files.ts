import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1 },
  steps: [
    {
      target: "tab-files",
      set: { tab: "files" },
      text: "Open the Files tab next to DevTools. It's a file manager for the device, right in the browser.",
    },
    {
      target: "files-list",
      action: "look",
      text: "App data is the app's private folder: settings, databases, the WebView's cookies and storage. On a normal phone you can't see it.",
    },
    {
      target: "file-shared_prefs",
      set: { filesFolder: "shared_prefs" },
      text: "shared_prefs holds the app's settings as small XML files.",
    },
    {
      target: "file-session.xml",
      action: "look",
      text: "Download one to check what the app really saved, for example whether a flag was set after onboarding.",
    },
    {
      target: "files-shared",
      set: { filesRoot: "shared", filesFolder: "" },
      text: "Shared storage is what other apps and the file picker see: Downloads, Pictures, DCIM.",
    },
    {
      target: "file-Download",
      set: { filesFolder: "Download" },
      text: "Open Download.",
    },
    {
      target: "files-upload",
      set: { fileUploaded: true },
      text: "Upload a file from your computer, or just drop it onto the list.",
    },
    {
      target: "file-receipt-test.pdf",
      action: "look",
      text: "It's on the device now. Pick it in the app's file picker to test an upload form.",
    },
  ],
} satisfies Scenario
