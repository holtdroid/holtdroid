import { describe, expect, test } from "bun:test"
import {
  type AppLike,
  appGroupKey,
  appInfoFor,
  appInfoKey,
  appLabel,
  defaultLocationFor,
  groupApps,
  multiLabelPackages,
  sameApp,
} from "./apps"

const build = (source: string, id: string, pkg?: string, label?: string): AppLike => ({
  source,
  id,
  app: pkg ? { package: pkg, label } : undefined,
})

describe("app grouping", () => {
  test("splits same package with different labels into separate apps", () => {
    const prod1 = build("store", "p1", "com.example.app", "Example")
    const prod2 = build("store", "p2", "com.example.app", "Example")
    const dev = build("slack", "d1", "com.example.app", "Example DEV")
    const other = build("github", "o1", "com.example.other", "Other")

    const groups = groupApps([prod1, dev, prod2, other])
    expect(groups).toHaveLength(3)
    expect(groups[0]).toMatchObject({ pkg: "com.example.app", label: "Example", items: [prod1, prod2] })
    expect(groups[1]).toMatchObject({ pkg: "com.example.app", label: "Example DEV", items: [dev] })
    expect(groups[2]).toMatchObject({ pkg: "com.example.other", label: "Other", items: [other] })
    expect(multiLabelPackages([prod1, dev, prod2, other])).toEqual(new Set(["com.example.app"]))
  })

  test("groups builds without labels under package and keeps unparsed builds separate", () => {
    const a = build("s", "1", "com.example.nolabel", "")
    const b = build("s", "2", "com.example.nolabel", "  ")
    const p1 = build("s", "3")
    const p2 = build("s", "4")

    const groups = groupApps([a, b, p1, p2])
    expect(groups).toHaveLength(3)
    expect(groups[0]).toMatchObject({
      key: "com.example.nolabel",
      pkg: "com.example.nolabel",
      label: "",
      items: [a, b],
    })
    expect(groups[1]).toMatchObject({ key: "s/3", pkg: undefined, items: [p1] })
    expect(groups[2]).toMatchObject({ key: "s/4", pkg: undefined, items: [p2] })
    expect(multiLabelPackages([a, b, p1, p2]).size).toBe(0)
  })

  test("sameApp and appGroupKey match trimmed labels", () => {
    const a = build("s", "1", "com.example.app", "App")
    const b = build("u", "2", "com.example.app", " App ")
    const c = build("u", "3", "com.example.app", "App Beta")
    const u = build("u", "4")

    expect(appLabel(b)).toBe("App")
    expect(appGroupKey(a)).toBe(appGroupKey(b))
    expect(sameApp(a, b)).toBe(true)
    expect(sameApp(a, c)).toBe(false)
    expect(sameApp(u, u)).toBe(false)
  })

  test("defaultLocationFor prefers package:label over bare package", () => {
    const locations = [
      { id: "ua", defaultFor: ["com.example.app"] },
      { id: "ie", defaultFor: ["com.example.app:Example"] },
    ]
    expect(defaultLocationFor(locations, "com.example.app", "Example")).toBe("ie")
    expect(defaultLocationFor(locations, "com.example.app", "Example DEV")).toBe("ua")
    expect(defaultLocationFor(locations, "com.example.app")).toBe("ua")
    expect(defaultLocationFor(locations, "com.example.other", "Other")).toBeUndefined()
  })

  test("appInfoFor resolves flavor overrides with package fallback", () => {
    const apps = new Map([
      ["com.example.app", { description: "Shared", pinned: false }],
      ["com.example.app:App", { name: "App Production", description: "Official", pinned: false }],
      ["com.example.app:App DEV", { name: "App Beta", pinned: true }],
    ])
    expect(appInfoKey("com.example.app", "App DEV", true)).toBe("com.example.app:App DEV")
    expect(appInfoKey("com.example.app", "App DEV", false)).toBe("com.example.app")
    expect(appInfoFor(apps, "com.example.app", "App")).toEqual({
      name: "App Production",
      description: "Official",
      pinned: false,
    })
    expect(appInfoFor(apps, "com.example.app", "App DEV")).toEqual({
      name: "App Beta",
      description: "Shared",
      pinned: true,
    })
  })
})
