import { describe, expect, test } from "bun:test"
import { codeLanguage, tokenize, unminify } from "@/lib/code-format"

describe("codeLanguage", () => {
  test("from the MIME type, then the first characters", () => {
    expect(codeLanguage("text/html; charset=utf-8", "")).toBe("html")
    expect(codeLanguage("text/css", "")).toBe("css")
    expect(codeLanguage("application/javascript", "")).toBe("js")
    expect(codeLanguage("application/problem+json", "")).toBe("json")
    expect(codeLanguage("image/svg+xml", "")).toBe("xml")
    expect(codeLanguage("text/plain", "  <!DOCTYPE html><html>")).toBe("html")
    expect(codeLanguage("text/plain", "hello")).toBeUndefined()
  })
})

describe("unminify", () => {
  test("puts one rule, statement or tag on a line", async () => {
    expect(await unminify("css", "a{color:red;margin:0}b{x:1}")).toBe(
      "a {\n  color: red;\n  margin: 0\n}\n\nb {\n  x: 1\n}",
    )
    expect(await unminify("js", "function f(a){return a+1}")).toBe("function f(a) {\n  return a + 1\n}")
    expect((await unminify("html", "<div><p>x</p><p>y</p></div>")).split("\n").length).toBeGreaterThan(2)
    expect(await unminify("json", '{"a":[1]}')).toBe('{\n  "a": [\n    1\n  ]\n}')
  })
})

describe("tokenize", () => {
  test("splits header values", () => {
    const kinds = (v: string) => tokenize(v).map((t) => `${t.kind}:${t.text}`)
    expect(kinds("public, max-age=60")).toEqual([
      "text:public",
      "punct:,",
      "text: ",
      "name:max-age",
      "punct:=",
      "number:60",
    ])
    expect(kinds('sid="a b"; Path=/')).toEqual([
      "name:sid",
      "punct:=",
      'string:"a b"',
      "punct:;",
      "text: ",
      "name:Path",
      "punct:=",
      "text:/",
    ])
    expect(kinds("https://x.example/a?b")).toEqual(["url:https://x.example/a?b"])
    expect(tokenize("").length).toBe(0)
  })
})
