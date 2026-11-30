import { describe, expect, test } from "bun:test"
import type { UIHierarchy } from "@/api/client"
import {
  ancestorsOf,
  hierarchyToXML,
  matchSelector,
  nodeAtPoint,
  shortClass,
  shortId,
  suggestSelectors,
} from "./ui-inspector"

const sample: UIHierarchy = {
  rotation: 0,
  package: "com.example.app",
  activity: ".LoginActivity",
  nodes: [
    {
      parent: -1,
      class: "android.widget.FrameLayout",
      package: "com.example.app",
      enabled: true,
      x: 0,
      y: 0,
      w: 360,
      h: 780,
    },
    {
      parent: 0,
      class: "android.widget.LinearLayout",
      resourceId: "com.example.app:id/form",
      package: "com.example.app",
      enabled: true,
      x: 0,
      y: 24,
      w: 360,
      h: 756,
    },
    {
      parent: 1,
      index: 0,
      class: "android.widget.EditText",
      resourceId: "com.example.app:id/email",
      description: "Email field",
      package: "com.example.app",
      clickable: true,
      enabled: true,
      x: 24,
      y: 160,
      w: 312,
      h: 48,
    },
    {
      parent: 1,
      index: 1,
      class: "android.widget.Button",
      resourceId: "com.example.app:id/sign_in",
      text: "Sign in",
      description: "Sign in",
      package: "com.example.app",
      clickable: true,
      enabled: true,
      x: 24,
      y: 296,
      w: 312,
      h: 48,
    },
    {
      parent: 1,
      index: 2,
      class: "android.widget.Button",
      text: "Forgot password",
      package: "com.example.app",
      clickable: true,
      enabled: true,
      x: 24,
      y: 360,
      w: 312,
      h: 40,
    },
  ],
}

describe("ui-inspector", () => {
  test("nodeAtPoint picks the smallest deepest containing view", () => {
    expect(nodeAtPoint(sample.nodes, 50, 180)).toBe(2)
    expect(nodeAtPoint(sample.nodes, 50, 310)).toBe(3)
    expect(nodeAtPoint(sample.nodes, 5, 5)).toBe(0)
    expect(nodeAtPoint(sample.nodes, 500, 500)).toBe(-1)
  })

  test("ancestors and short labels", () => {
    expect(ancestorsOf(sample.nodes, 3)).toEqual([1, 0])
    expect(shortClass("android.widget.Button")).toBe("Button")
    expect(shortId("com.example.app:id/sign_in")).toBe("sign_in")
  })

  test("matchSelector handles id, accessibility id, class, text, uiautomator and xpath", () => {
    expect(matchSelector(sample, "id", "com.example.app:id/sign_in").matches).toEqual([3])
    expect(matchSelector(sample, "id", "sign_in").matches).toEqual([3])
    expect(matchSelector(sample, "accessibility id", "Email field").matches).toEqual([2])
    expect(matchSelector(sample, "class name", "android.widget.Button").matches).toEqual([3, 4])
    expect(matchSelector(sample, "class name", "Button").matches).toEqual([3, 4])
    expect(matchSelector(sample, "text", "forgot").matches).toEqual([4])
    expect(
      matchSelector(
        sample,
        "-android uiautomator",
        'new UiSelector().className("android.widget.Button").text("Sign in")',
      ).matches,
    ).toEqual([3])
    expect(
      matchSelector(sample, "-android uiautomator", 'new UiSelector().className("android.widget.Button").instance(1)')
        .matches,
    ).toEqual([4])
    expect(matchSelector(sample, "xpath", '//android.widget.Button[@text="Sign in"]').matches).toEqual([3])
    expect(matchSelector(sample, "xpath", '//*[contains(@resource-id, "email")]').matches).toEqual([2])
    expect(matchSelector(sample, "xpath", "(//android.widget.Button)[2]").matches).toEqual([4])
    expect(matchSelector(sample, "-android uiautomator", "not a selector").error).toBeDefined()
  })

  test("suggestSelectors produces unique Appium and Selenide snippets", () => {
    const list = suggestSelectors(sample, 3)
    expect(list.map((s) => s.strategy)).toEqual(["id", "accessibility id", "-android uiautomator", "xpath"])
    expect(list[0]).toMatchObject({
      value: "com.example.app:id/sign_in",
      matches: 1,
      appium: 'driver.findElement(AppiumBy.id("com.example.app:id/sign_in"))',
      selenide: '$(AppiumBy.id("com.example.app:id/sign_in"))',
    })
  })

  test("hierarchyToXML uses class names as XML tags", () => {
    const xml = hierarchyToXML(sample)
    expect(xml).toContain('<android.widget.Button index="1"')
    expect(xml).toContain('resource-id="com.example.app:id/sign_in"')
  })
})
