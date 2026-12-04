import agentDoc from "../../../web/openapi-agent.json"
import portalDoc from "../../../web/openapi.json"
import { buildModel, type ApiModel, type Method, type Note, type OpenAPIDoc } from "./openapi"

export type ApiKind = "portal" | "agent"

export interface ApiSpec {
  kind: ApiKind
  doc: OpenAPIDoc
  model: ApiModel
  path: string
  label: string
  heading: string
  lead: string
  base: string
}

const portalOp = (id: string, label: string) => ({ href: `/api/#op-${id}`, label })

function portalNotes(_: Method, path: string): Note[] {
  if (path === "/api/v1/account" || path.startsWith("/api/v1/account/")) {
    return [
      {
        blocked: false,
        text: "Access tokens (hd_…) get 403 here: use a signed-in browser session or the client's holtdroid token.",
      },
    ]
  }
  if (path === "/api/v1/connect/codes") {
    return [{ blocked: false, text: "Called by the portal's Connect dialog; access tokens get 403 here." }]
  }
  if (path === "/api/v1/connect/enroll" || path === "/api/v1/connect/refresh") {
    return [
      {
        blocked: false,
        text: "Called by the holtdroid client, with no sign-in: the code or refresh token in the body is the proof.",
      },
    ]
  }
  return []
}

function agentNotes(method: Method, path: string): Note[] {
  const blocked = (text: string, link?: Note["link"]): Note[] => [{ blocked: true, text, ...(link ? { link } : {}) }]
  if (path === "/v1/webdriver") {
    return blocked("The portal doesn't proxy it: WebDriver sessions go through /wd/hub.", {
      href: "/tools/webdriver/",
      label: "WebDriver",
    })
  }
  if (path === "/v1/install") {
    return blocked("The portal doesn't proxy it.", portalOp("installSessionArtifact", "Install a build"))
  }
  if ((path === "/v1/camera" || path === "/v1/camera/file") && method !== "get") {
    return blocked("The portal doesn't proxy it.", portalOp("setSessionCamera", "Set the session's camera"))
  }
  if (path === "/v1/microphone" && method !== "get") {
    return blocked("The portal doesn't proxy it.", portalOp("setSessionMicrophone", "Set the session's microphone"))
  }
  if (path.startsWith("/v1/app-data")) {
    return blocked("The portal doesn't proxy it.", portalOp("saveSessionAppData", "Save the session's app data"))
  }
  if (path.startsWith("/v1/devtools")) {
    return [
      { blocked: false, text: "Needs an api token, or an mcp token for a session you own (admins: any session)." },
    ]
  }
  if ((path.startsWith("/v1/scripts") || path === "/v1/mitm/rules") && method !== "get") {
    return [{ blocked: false, text: "Only the session's owner or an admin may call it." }]
  }
  return []
}

const publicPortalPath = (path: string) =>
  path.startsWith("/api/v1/auth") ||
  path.startsWith("/api/v1/shared/") ||
  path.startsWith("/api/v1/watch/") ||
  path === "/api/v1/connect/enroll" ||
  path === "/api/v1/connect/refresh"

const portal = portalDoc as unknown as OpenAPIDoc
const agent = agentDoc as unknown as OpenAPIDoc

export const specs: Record<ApiKind, ApiSpec> = {
  portal: {
    kind: "portal",
    doc: portal,
    path: "/api/",
    label: "Portal",
    heading: "Portal REST API",
    lead: "Everything the portal's UI does: builds, sessions, recordings, sign-in and administration. Scripts, CI jobs and bots call the same JSON API with an access token.",
    base: "/api/v1",
    model: buildModel(portal, {
      prefix: "/api/v1/",
      base: "$H",
      order: [
        "sessions",
        "artifacts",
        "uploads",
        "sources",
        "apps",
        "webviews",
        "providers",
        "events",
        "recordings",
        "shared",
        "watch",
        "app-data",
        "media",
        "pixel-perfect",
        "scripts",
        "dns-presets",
        "network-backends",
        "ssh",
        "connect",
        "adb",
        "mcp",
        "map",
        "ip-info",
        "icons",
        "auth",
        "me",
        "account",
        "admin",
      ],
      notes: portalNotes,
      isPublic: publicPortalPath,
      titles: {
        artifacts: "Builds",
        auth: "Sign-in",
        connect: "Connect client",
        events: "Live events",
        shared: "Shared recordings",
        ssh: "SSH and tunnels",
        watch: "Live share",
      },
    }),
  },
  agent: {
    kind: "agent",
    doc: agent,
    path: "/api/agent/",
    label: "Device agent",
    heading: "Device agent API",
    lead: "The API of the agent next to each device: input, apps, DevTools, MITM, DNS, network, scripts and tunnels. The portal proxies it for every running session.",
    base: "/s/{provider}/{session}",
    model: buildModel(agent, {
      prefix: "/v1/",
      base: "$H/s/$P/$ID",
      order: [
        "status",
        "state",
        "health",
        "device",
        "screen",
        "app",
        "install",
        "app-data",
        "devtools",
        "webdriver",
        "mitm",
        "dns",
        "network",
        "connections",
        "tunnels",
        "scripts",
        "logcat",
        "clipboard",
        "camera",
        "microphone",
        "vibrations",
        "recording",
        "metrics",
        "adb",
      ],
      notes: agentNotes,
      titles: {
        app: "App",
        mitm: "MITM proxy",
        connections: "Connections",
      },
    }),
  },
}
