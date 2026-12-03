import { describe, expect, test } from "bun:test"
import agentDoc from "../../../web/openapi-agent.json"
import { specs } from "./api-specs"
import portalDoc from "../../../web/openapi.json"
import {
  buildModel,
  constraints,
  example,
  groupOf,
  groupTitle,
  humanize,
  pathParts,
  typeLabel,
  type OpenAPIDoc,
  type Schema,
} from "./openapi"

const opts = { prefix: "/api/v1/", base: "$H", order: ["sessions", "admin"], titles: { artifacts: "Builds" } }

describe("humanize", () => {
  test.each([
    ["listSessions", "List sessions"],
    ["createDNSPreset", "Create DNS preset"],
    ["getMCPInfo", "Get MCP info"],
    ["lookupWatchIPInfo", "Lookup watch IP info"],
    ["adbRun", "ADB run"],
    ["runDevToolsCDP", "Run DevTools CDP"],
    ["startWebDriver", "Start WebDriver"],
    ["login", "Login"],
    ["uiHierarchy", "UI hierarchy"],
    ["getMITMCA", "Get MITM CA"],
    ["getMITMHAR", "Get MITM HAR"],
  ])("%s", (id, want) => {
    expect(humanize(id)).toBe(want)
  })
})

describe("groups", () => {
  test.each([
    ["/api/v1/sessions/{provider}/{id}", "/api/v1/", "sessions"],
    ["/api/v1/dns-presets", "/api/v1/", "dns-presets"],
    ["/v1/mitm/rules", "/v1/", "mitm"],
  ])("%s", (path, prefix, want) => {
    expect(groupOf(path, prefix)).toBe(want)
  })

  test("titles", () => {
    expect(groupTitle("dns-presets", {})).toBe("DNS presets")
    expect(groupTitle("app-data", {})).toBe("App data")
    expect(groupTitle("artifacts", { artifacts: "Builds" })).toBe("Builds")
  })
})

describe("typeLabel", () => {
  const cases: [Schema, string][] = [
    [{ $ref: "#/components/schemas/SessionView" }, "SessionView"],
    [{ type: "array", items: { $ref: "#/components/schemas/Item" } }, "Item[]"],
    [{ type: "array", items: { type: "string" } }, "string[]"],
    [{ type: "object", additionalProperties: { type: "integer" } }, "map<string, integer>"],
    [{ oneOf: [{ title: "Event a" }, { title: "Event b" }] }, "Event a | Event b"],
    [{ type: "object", title: "Event sessions", properties: {} }, "Event sessions"],
    [{}, "any"],
  ]
  test.each(cases)("%j", (s, want) => {
    expect(typeLabel(s)).toBe(want)
  })
})

test("pathParts marks parameters", () => {
  expect(pathParts("/v1/{a}/b/{c}")).toEqual([
    { text: "/v1/", param: false },
    { text: "{a}", param: true },
    { text: "/b/", param: false },
    { text: "{c}", param: true },
  ])
})

test("example fills required fields and stops on cycles", () => {
  const schemas: Record<string, Schema> = {
    Node: {
      type: "object",
      required: ["name", "kind", "child", "at"],
      properties: {
        name: { type: "string" },
        kind: { type: "string", enum: ["a", "b"] },
        child: { $ref: "#/components/schemas/Node" },
        at: { type: "string", format: "date-time" },
        optional: { type: "integer" },
      },
    },
  }
  expect(example({ $ref: "#/components/schemas/Node" }, schemas)).toEqual({
    name: "string",
    kind: "a",
    child: {},
    at: "2026-01-01T00:00:00Z",
  })
})

describe("the generated documents", () => {
  const portal = buildModel(portalDoc as unknown as OpenAPIDoc, opts)
  const agent = buildModel(agentDoc as unknown as OpenAPIDoc, { ...opts, prefix: "/v1/", base: "$H/s/$P/$ID" })

  test.each([
    ["portal", portal, portalDoc],
    ["agent", agent, agentDoc],
  ] as const)("%s keeps every operation and schema", (_, model, doc) => {
    const raw = doc as unknown as OpenAPIDoc
    const total = Object.values(raw.paths).reduce(
      (n, item) => n + ["get", "post", "put", "patch", "delete"].filter((m) => m in item).length,
      0,
    )
    expect(model.count).toBe(total)
    expect(model.groups.flatMap((g) => g.ops)).toHaveLength(total)
    expect(model.schemas).toHaveLength(Object.keys(raw.components?.schemas ?? {}).length)
    const anchors = model.groups.flatMap((g) => g.ops.map((o) => o.anchor))
    expect(new Set(anchors).size).toBe(anchors.length)
  })

  test("groups follow the given order", () => {
    expect(portal.groups[0]?.id).toBe("sessions")
    expect(portal.groups[1]?.id).toBe("admin")
    expect(portal.groups.find((g) => g.id === "artifacts")?.title).toBe("Builds")
  })

  test("curl uses the bearer token and a JSON body", () => {
    const create = portal.groups.flatMap((g) => g.ops).find((o) => o.id === "createSession")
    expect(create?.curl).toStartWith('curl -s -X POST "$H/api/v1/sessions"')
    expect(create?.curl).toContain('-H "Authorization: Bearer $HOLTDROID_TOKEN"')
    expect(create?.curl).toContain("-d '{")
  })

  const op = (model: typeof portal, id: string) => {
    const found = model.groups.flatMap((g) => g.ops).find((o) => o.id === id)
    if (!found) throw new Error(id)
    return found
  }

  test("agent paths go through the session proxy", () => {
    expect(op(agent, "getDevice").curl).toContain('"$H/s/$P/$ID/v1/device"')
  })

  test("path parameters become shell variables", () => {
    expect(op(portal, "extendSession").curl).toContain('"$H/api/v1/sessions/${P}/${ID}/extend"')
  })

  test("required query parameters are in the URL", () => {
    expect(op(portal, "getSessionStats").curl).toContain("?since=2026-01-01T00%3A00%3A00Z")
  })

  test("streams and binary downloads get the right flags", () => {
    expect(op(portal, "streamEvents").curl).toStartWith("curl -sN ")
    expect(op(agent, "screenshot").curl).toContain("-o out ")
    expect(op(portal, "downloadAppData").curl).toContain("-o out.tar.zst")
  })

  test("multipart bodies list their required fields", () => {
    const frame = op(portal, "addPixelFrame").curl
    expect(frame).toContain("-F screen=@screen.png")
    expect(frame).toContain("-F reference=@reference.png")
    expect(frame).toContain("--form-string 'frame={}'")
    expect(op(portal, "uploadArtifact").curl).toContain("-F file=@app.apk")
  })

  test("public endpoints have no token", () => {
    const real = specs.portal.model
    expect(op(real, "login").curl).not.toContain("Authorization")
    expect(op(real, "enrollComputer").curl).not.toContain("Authorization")
    expect(op(real, "listSessions").curl).toContain("Authorization")
  })

  test("agent notes mark what the portal doesn't proxy", () => {
    const real = specs.agent.model
    expect(op(real, "installApp").notes[0]?.blocked).toBe(true)
    expect(op(real, "getCamera").notes).toEqual([])
    expect(op(real, "setCamera").notes[0]?.link?.href).toBe("/api/#op-setSessionCamera")
    expect(op(real, "resetWebDriverApp").notes).toEqual([])
  })

  test("replies keep headers and every content type", () => {
    expect(op(portal, "login").replies[0]?.headers.map((h) => h.name)).toEqual(["Set-Cookie"])
    const shot = op(agent, "screenshot").replies.find((r) => r.status === "200")
    expect(shot?.contentTypes).toEqual(["image/jpeg", "image/png"])
    expect(shot?.headers.map((h) => h.name)).toContain("X-Holtdroid-Scale")
  })

  test("parameters carry their constraints", () => {
    const limit = op(portal, "listAuditEvents").params.find((p) => p.name === "limit")
    expect(constraints(limit?.schema ?? {})).toEqual(["int64", "1–500", "default 100"])
  })

  test("schemas know the operations that use them", () => {
    const view = portal.schemas.find((s) => s.name === "SessionView")
    expect(view?.usedBy.map((o) => o.id)).toContain("listSessions")
  })
})
