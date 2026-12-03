import { describe, expect, test } from "bun:test"
import { existsSync, readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { renderToStaticMarkup } from "react-dom/server"

Bun.plugin({
  name: "vite-url",
  setup(build) {
    build.onResolve({ filter: /\?url$/ }, (args) => ({ path: args.path, namespace: "vite-url" }))
    build.onLoad({ filter: /.*/, namespace: "vite-url" }, () => ({
      contents: 'export default "asset.svg"',
      loader: "js",
    }))
  },
})

const { Portal } = await import("./portal")
const { guideIds, loadScenario } = await import("./scenarios")
const { apply, stateAt } = await import("./state")

const docs = join(import.meta.dir, "../content/docs")

function pages(id: string) {
  const dir = join(docs, "guides")
  return readdirSync(dir)
    .map((section) => join(dir, section, `${id}.mdx`))
    .filter((file) => existsSync(file))
}

describe.each(guideIds)("%s", (id) => {
  test("every step has text", async () => {
    const sc = await loadScenario(id)
    expect(sc.steps.length).toBeGreaterThan(0)
    for (const step of sc.steps) {
      expect(step.text.trim()).not.toBe("")
      expect(step.text).not.toContain("TODO")
    }
  })

  test("every step points at something on the screen", async () => {
    const sc = await loadScenario(id)
    let s = stateAt(sc, { index: 0, phase: "move", typed: 0 })
    for (const [i, step] of sc.steps.entries()) {
      if (step.target) {
        const html = renderToStaticMarkup(<Portal s={s} />)
        expect(html.includes(`data-g="${step.target}"`), `step ${i + 1} targets “${step.target}”`).toBe(true)
      }
      s = apply(s, step)
    }
  })

  test("has one page", () => {
    const files = pages(id)
    expect(files.length).toBe(1)
    for (const file of files) expect(readFileSync(file, "utf8")).toContain(`<Guide id="${id}" />`)
  })
})
