import type { View } from "../../guides/showcase"
import type { PortalState } from "../../guides/types"
import type { IconName } from "../dock/icons"
import type { Frame } from "./Scene"

export const hero: { frames: Frame[]; narrow: View[] } = {
  frames: [
    {
      label: "01 Configure",
      hold: 1500,
      state: { dialog: "launch", android: "16", webview: "builtin", location: "none" },
    },
    { label: "01 Configure", hold: 1500, state: { location: "nl", webview: "beta" } },
    { label: "01 Configure", hold: 1500, state: { android: "15", record: true } },
    {
      label: "02 Boot",
      hold: 1000,
      state: { dialog: "none", page: "session", sessions: 1, start: "provisioning" },
    },
    { label: "02 Boot", hold: 1000, state: { start: "booting" } },
    { label: "02 Boot", hold: 1000, state: { start: "installing" } },
    { label: "02 Boot", hold: 1000, state: { start: "instrumenting" } },
    {
      label: "03 Debug",
      hold: 2000,
      state: { start: "ready", tab: "devtools", devtools: "network", request: "none" },
    },
    { label: "03 Debug", hold: 2600, state: { request: "catalog" } },
    {
      label: "04 AI agent",
      hold: 2400,
      state: { page: "mcp", mcpStep: 0, dataCleared: true, phoneText: "", dark: false },
    },
    { label: "04 AI agent", hold: 2400, state: { mcpStep: 1, dataCleared: false } },
    { label: "04 AI agent", hold: 3400, state: { mcpStep: 2, phoneText: "Cedar cone" } },
    {
      label: "05 Tests",
      hold: 2200,
      state: { page: "tests", testsStep: 0, dataCleared: true, phoneText: "", dark: false },
    },
    { label: "05 Tests", hold: 2200, state: { testsStep: 1, dataCleared: false } },
    { label: "05 Tests", hold: 4200, state: { testsStep: 2, phoneText: "Cedar cone" } },
  ],
  narrow: [
    [90, 58, 680, 640],
    [325, 90, 530, 499],
    [300, 100, 560, 527],
    [410, 20, 680, 640],
    [410, 20, 680, 640],
  ],
}

export const recording: { frames: Frame[]; narrow: View } = {
  frames: [
    { hold: 1400, state: { page: "recording", sessions: 1, recTab: "findings", markers: 0, recPlaying: true } },
    { hold: 1200, state: { markers: 1 } },
    { hold: 1200, state: { markers: 2 } },
    { hold: 1600, state: { recTab: "network" } },
    { hold: 2500, state: { toast: "rec-link" } },
  ],
  narrow: [229, 40, 950, 620],
}

export function cumulate(frames: Frame[]): Partial<PortalState>[] {
  const out: Partial<PortalState>[] = []
  for (const f of frames) out.push({ ...out.at(-1), ...f.state })
  return out
}

export type Vignette = "vpn" | "network" | "clipboard" | "appdata" | "quick" | "logcat"

export type Tile = {
  title: string
  text: string
  href: string
  size: "xl" | "l" | "m" | "s"
  scene?: { state: Partial<PortalState>; view: View; label: string }
  vignette?: Vignette
}

const ready: Partial<PortalState> = { page: "session", sessions: 1, start: "ready" }

export const bento: Tile[] = [
  {
    title: "The screen, in the tab",
    text: "Streamed with scrcpy and decoded by WebCodecs: H.264 by default, H.265 or AV1 where the browser decodes them, up to 1080p, with the device's audio and a USB keyboard that types in any layout.",
    href: "/start/introduction/",
    size: "xl",
    scene: { state: ready, view: [17, 100, 590, 540], label: "A device's screen with its controls" },
  },
  {
    title: "DevTools for every WebView",
    text: "Debugging is switched on at runtime, so the APK is installed exactly as shipped. Elements, console and network for every WebView in the app.",
    href: "/concepts/devtools/",
    size: "l",
    scene: {
      state: { ...ready, tab: "devtools", devtools: "console" },
      view: [603, 104, 566, 540],
      label: "Chrome DevTools console next to the screen",
    },
  },
  {
    title: "A country per device",
    text: "Where VPN locations are configured, each device reaches the internet through its own. Switch it from the session without restarting.",
    href: "/concepts/vpn/",
    size: "s",
    vignette: "vpn",
  },
  {
    title: "Bad networks on purpose",
    text: "Networks from 5G down to GPRS, a region's round trips to CDNs, and scenarios like a subway ride. Emulator sessions with a VPN location.",
    href: "/session-tools/network/",
    size: "s",
    vignette: "network",
  },
  {
    title: "Clipboard both ways",
    text: "Copy on your computer, paste on the device, and back. Or only one way.",
    href: "/guides/conditions/clipboard/",
    size: "s",
    vignette: "clipboard",
  },
  {
    title: "DNS, routes and WebSockets",
    text: "Every lookup with rewrites to your own addresses, every connection with its country and network, every socket frame taken apart.",
    href: "/session-tools/dns/",
    size: "m",
    scene: {
      state: { ...ready, tab: "dns", dnsQuery: "api" },
      view: [603, 104, 566, 330],
      label: "The DNS log of a session",
    },
  },
  {
    title: "Pixel perfect",
    text: "Lay the design mockup over a picture of the screen, mark what is off and export one picture with everything.",
    href: "/session-tools/pixel-perfect/",
    size: "m",
    scene: {
      state: {
        ...ready,
        tab: "pixel-perfect",
        ppReference: true,
        ppOpacity: 50,
        ppPaused: true,
        ppMarks: 3,
        ppRuler: true,
      },
      view: [305, 104, 864, 540],
      label: "A design mockup over a picture of the screen, with three marked differences and the ruler",
    },
  },
  {
    title: "MITM proxy and traffic rules",
    text: "Decrypt HTTPS with a per-session CA to inspect native and WebView requests, cache headers and WebSockets — or block, mock, redirect and rewrite responses live.",
    href: "/session-tools/mitm/",
    size: "m",
    scene: {
      state: { ...ready, tab: "mitm" },
      view: [603, 104, 566, 330],
      label: "The MITM traffic proxy showing decrypted requests and WebSockets",
    },
  },
  {
    title: "Native UI Inspector",
    text: "Capture snapshots with clickable view bounds, verify id, XPath and UiSelector locators live, copy ready Appium or Selenide code, and tap or type straight onto the device.",
    href: "/session-tools/inspector/",
    size: "m",
    scene: {
      state: { ...ready, tab: "inspector" },
      view: [603, 148, 566, 360],
      label: "The Inspector tab with highlighted bounds, hierarchy tree and selector tester",
    },
  },
  {
    title: "App data saves",
    text: "Save the app's sign-in, settings and WebView storage, and start the next session already logged in.",
    href: "/concepts/app-data/",
    size: "s",
    vignette: "appdata",
  },
  {
    title: "One-click launch, deep links",
    text: "⚡ repeats your last launch. In a session, the Deep link tab opens links and the App row grants permissions and clears data.",
    href: "/guides/first-steps/quick-launch/",
    size: "s",
    vignette: "quick",
  },
  {
    title: "Logcat, files, terminal",
    text: "Logcat for the app or the whole device, a notice when it crashes, the app's files, and a shell next to the screen.",
    href: "/session-tools/logcat/",
    size: "s",
    vignette: "logcat",
  },
]

export const kept: { text: string; tone: "ok" | "mu" | "in" | "er" | "wa" | "vi" }[] = [
  { text: "Screen and taps", tone: "ok" },
  { text: "Logcat of the whole device", tone: "mu" },
  { text: "Decrypted HTTPS & WebView traffic", tone: "in" },
  { text: "Console and exceptions", tone: "er" },
  { text: "WebSocket messages", tone: "in" },
  { text: "DNS and connections", tone: "in" },
  { text: "VPN location and network conditions", tone: "wa" },
  { text: "CPU, memory and frames", tone: "vi" },
]

export const recordingLinks = {
  primary: { label: "Record and share", href: "/guides/recordings/record-share/" },
  secondary: { label: "Bug report guide", href: "/guides/recordings/bug-report/" },
  text: { label: "Recordings", href: "/concepts/recordings/" },
}

export const more: { icon: IconName; title: string; text: string; href: string }[] = [
  {
    icon: "layers",
    title: "Any WebView version",
    text: "Start with a Chromium build of the milestone a bug was reported on.",
    href: "/concepts/webview-versions/",
  },
  {
    icon: "camera",
    title: "Camera and microphone",
    text: "A test card or your own camera, a test signal or your own mic.",
    href: "/concepts/camera/",
  },
  {
    icon: "globe",
    title: "Device settings",
    text: "Language, time zone, dark theme, battery.",
    href: "/guides/conditions/device-settings/",
  },
  {
    icon: "wifi",
    title: "Cache and CDN findings",
    text: "How the WebViews' requests use the HTTP cache and a CDN.",
    href: "/session-tools/cache/",
  },
  {
    icon: "rocket",
    title: "Switch the app's version",
    text: "Another build on the running device, with or without its data.",
    href: "/guides/app/switch-version/",
  },
  {
    icon: "bug",
    title: "Crash to error line",
    text: "From the crash notice to the exact error in logcat.",
    href: "/guides/app/crash/",
  },
  {
    icon: "chart",
    title: "Limits and idle timeout",
    text: "Bounded devices, idle ones reclaimed, one click to extend.",
    href: "/guides/first-steps/limits/",
  },
  {
    icon: "chrome",
    title: "Holtdroid WebView",
    text: "A WebView test browser with DevTools unlocked.",
    href: "/tools/webview/",
  },
  {
    icon: "zap",
    title: "Frida scripts",
    text: "Saved library with typed parameters, loaded at app start or run live.",
    href: "/concepts/frida-scripts/",
  },
  {
    icon: "shield",
    title: "Live traffic mocks",
    text: "Block, mock, redirect or rewrite HTTP bodies and SSE without a proxy app.",
    href: "/session-tools/mitm/",
  },
  {
    icon: "puzzle",
    title: "WebDriver & Appium",
    text: "Chrome, WebViews and native apps over /wd/hub with standard clients.",
    href: "/tools/webdriver/",
  },
  {
    icon: "key",
    title: "CI accounts & tokens",
    text: "Scoped access tokens for test suites with their own device limits.",
    href: "/configuration/authentication/",
  },
]

export const compare: { topic: string; usual: string; here: string }[] = [
  {
    topic: "A device",
    usual: "A phone on your desk, or an emulator on your machine",
    here: "Android 11–16 in a browser tab, launched from the build's row",
  },
  {
    topic: "DevTools",
    usual: "A USB cable, developer options, chrome://inspect, and a build with WebView debugging on",
    here: "Switched on at runtime for every WebView; the APK is installed as shipped",
  },
  {
    topic: "HTTPS traffic",
    usual: "Charles or mitmproxy on your laptop, installing a CA by hand and patching Android 14+ stores",
    here: "Per-session MITM proxy with one-click CA, live mocks, rewrites and HAR export",
  },
  {
    topic: "Automated UI tests",
    usual: "A separate Appium/Selenium farm, custom client wrappers and no network or log context on failures",
    here: "/wd/hub for Chrome, WebViews and native UI with standard clients, VPN, MITM and recorded failure markers",
  },
  {
    topic: "A WebView version",
    usual: "Whatever the device ships",
    here: "The built-in one or a Chromium build picked at launch",
  },
  {
    topic: "A country",
    usual: "A VPN app on the phone",
    here: "A VPN location per device, picked at launch or switched live",
  },
  {
    topic: "A bad network",
    usual: "Hope the train goes into a tunnel",
    here: "Network presets and scenarios like a subway ride",
  },
  {
    topic: "Sharing the bug",
    usual: "A screen recording and pasted logs",
    here: "One recording link with network, logcat and markers",
  },
  {
    topic: "Getting a build",
    usual: "Downloading from chat and sideloading",
    here: "Slack, S3 and GitHub builds already on the Apps page",
  },
]

export const operate: { icon?: IconName; title: string; text: string; chips?: string[] }[] = [
  {
    title: "Android in containers",
    text: "redroid on the node's own kernel, several devices per node, with ARM translation for 64-bit ARM builds.",
  },
  {
    icon: "phone",
    title: "Real phones too",
    text: "USB phones on a small host join the same portal, with or without root.",
  },
  {
    icon: "server",
    title: "A fair line",
    text: "Slots per node and per provider. When every device is busy, a launch waits in line; idle devices are reclaimed.",
  },
  {
    icon: "shield",
    title: "Sign-in your way",
    text: "Anonymous animal names, a shared password, OIDC, a forward-auth proxy, or users who sign in with Slack or GitLab.",
    chips: ["anonymous", "password", "oidc", "header", "users"],
  },
  {
    icon: "chart",
    title: "Observable",
    text: "Prometheus metrics, OpenTelemetry traces and audit events to stdout, OTLP or a webhook.",
  },
  {
    icon: "key",
    title: "No lock-in",
    text: "Secrets from env, files or OpenBao. Storage on disk or S3. Any VPN that sing-box speaks.",
  },
]

export const operateLinks = [
  { label: "Docker Compose", href: "/start/docker/", primary: true },
  { label: "Kubernetes", href: "/start/installation/" },
  { label: "Configuration", href: "/configuration/overview/" },
  { label: "Architecture", href: "/concepts/architecture/" },
]

export const automationChips = [
  "Selenium & Selenide",
  "Appium AndroidDriver",
  "Chrome & WebView + se:cdp",
  "Native UiAutomator2",
  "VPN & bad network mid-test",
  "MITM rules & Frida scripts",
  "Recordings & test markers",
]

export const automationLinks = [
  { label: "WebDriver & Appium", href: "/tools/webdriver/", primary: true },
  { label: "UI Inspector", href: "/session-tools/inspector/" },
  { label: "Scripts & rules", href: "/concepts/frida-scripts/" },
]

export const mcpChips = [
  "3 tools · ~500 tokens",
  "Claude Code, Cursor & Codex",
  "Antigravity & VS Code",
  "UI tree diffs & WebView DOM",
  "adb.run, logcat, MITM & Frida",
  "Appium/Selenide selector ranking",
  "Installable Agent Skill",
]

export const mcpLinks = [
  { label: "AI agents (MCP)", href: "/tools/mcp/", primary: true },
  { label: "Configuration", href: "/configuration/overview/#mcp-server" },
]

export const developerLinks = [
  { label: "Connect your computer", href: "/guides/developers/connect-computer/", primary: true },
  { label: "How it works", href: "/concepts/ssh/" },
]

export const ticker = [
  "scrcpy screen",
  "WebView DevTools",
  "UI Inspector",
  "MITM HTTPS proxy",
  "Traffic rules",
  "Frida scripts",
  "WebDriver & Appium",
  "MCP for AI agents",
  "Clipboard sync",
  "VPN per device",
  "Network conditions",
  "Recordings",
  "App data saves",
  "Pixel perfect",
  "Logcat",
  "DNS",
  "Routes",
  "WebSockets",
  "Cache",
  "Files",
  "Terminal",
  "Camera & microphone",
  "Real USB phones",
  "Slack and GitLab sign-in",
  "Docker Compose",
  "Helm",
  "x86_64 & arm64",
]

export const stats: { parts: (string | number)[]; label: string }[] = [
  { parts: [11, "–", 16], label: "Android versions, one image each" },
  { parts: ["0"], label: "bytes changed in your APK" },
  { parts: ["~", 10, " s"], label: "to a freshly booted device" },
  { parts: [1], label: "browser tab for the screen, DevTools, traffic and logs" },
  { parts: [3], label: "MCP tools that hand AI agents the whole device" },
]
