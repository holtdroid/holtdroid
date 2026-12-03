export type Lang = "en" | "ru" | "uk"

export type Text = Record<Lang, string>

export type Page = "home" | "session" | "recordings" | "recording" | "computers" | "mcp" | "tests"

export type Dialog = "none" | "launch" | "upload" | "network"

export type Panel =
  | "none"
  | "app"
  | "network"
  | "gps"
  | "ssh"
  | "display"
  | "clipboard"
  | "battery"
  | "language"
  | "time"
  | "recording"
  | "device"
  | "versions"
  | "quick"
  | "devices"

export type DeviceTab = "environment" | "media" | "app"

export type Tab =
  | "devtools"
  | "inspector"
  | "pixel-perfect"
  | "mitm"
  | "dns"
  | "routes"
  | "logcat"
  | "files"
  | "terminal"
  | "deep-link"

export type StartState =
  | "provisioning"
  | "booting"
  | "installing"
  | "restoring"
  | "instrumenting"
  | "ready"
  | "stopping"

export type PortalState = {
  page: Page
  mcpStep: 0 | 1 | 2
  testsStep: 0 | 1 | 2
  dialog: Dialog
  panel: Panel
  deviceTab: DeviceTab
  toast: "none" | "crash" | "uploaded" | "saved" | "bundle" | "copied" | "rec-link" | "installing" | "installed"

  provider: "emulator" | "physical"
  android: "13" | "14" | "15" | "16"
  screen: "pixel" | "small" | "tablet"
  webview: "builtin" | "stable" | "beta"
  location: "none" | "nl" | "kz" | "us" | "pl"
  appData: "fresh" | "saved"
  cache: boolean
  record: boolean

  uploadFile: boolean
  uploadNote: string
  uploadPrivate: boolean
  uploadProgress: number
  uploaded: boolean

  search: string
  sessions: number
  idleMinutes: number

  start: StartState
  version: "2.4.0" | "2.3.1" | "2.5.0-rc1"
  keepData: boolean
  appRunning: boolean
  tab: Tab

  devtools: "elements" | "console" | "network"
  request: "none" | "catalog" | "cart" | "price"
  socket: "none" | "price" | "order"

  network: "full" | "lte" | "hspa" | "edge" | "subway"
  locationBusy: boolean
  geo: "amsterdam" | "almaty" | "warsaw"
  route: boolean
  clipboardMode: "both" | "to" | "from"
  phoneText: string
  locale: "en" | "uk" | "de"
  timeZone: "amsterdam" | "almaty" | "newyork"
  dark: boolean
  battery: number
  saver: boolean

  deeplink: string
  cameraGranted: boolean
  notificationsGranted: boolean
  dataCleared: boolean

  logScope: "app" | "all"
  logLevel: "verbose" | "error"
  crashed: boolean

  filesRoot: "shared" | "app" | "tmp"
  filesFolder: "" | "shared_prefs" | "Download"
  fileUploaded: boolean

  dnsView: "queries" | "rewrites"
  dnsQuery: "none" | "api"
  dnsRewrite: boolean
  routeName: "none" | "api"
  routesFlagged: boolean

  ppReference: boolean
  ppOpacity: number
  ppPaused: boolean
  ppMarks: number
  ppBlend: "normal" | "difference"
  ppRuler: boolean
  ppExport: boolean
  ppSaved: number
  ppFrame: boolean

  recording: boolean
  markers: number
  recTime: number
  recPlaying: boolean
  recTab: "findings" | "logcat" | "network" | "console" | "websockets" | "dns" | "pixel-perfect"

  bundling: number

  terminal: number
  computerOnline: boolean
  portPublished: boolean
  phoneUrl: "app" | "dev"
}

export type TextKey = { [K in keyof PortalState]: string extends PortalState[K] ? K : never }[keyof PortalState]

export type Step = {
  text: Text
  target?: string
  action?: "click" | "hover" | "type" | "look"
  set?: Partial<PortalState>
  type?: { key: TextKey; value: string }
  hold?: number
}

export type Scenario = {
  initial?: Partial<PortalState>
  height?: number
  steps: Step[]
}
