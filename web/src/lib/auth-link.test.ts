import { describe, expect, test } from "bun:test"
import { splitAuthLink } from "./auth-link"

describe("splitAuthLink", () => {
  test.each([
    ["", undefined, ""],
    ["#t=1m&tab=logcat", undefined, "#t=1m&tab=logcat"],
    ["#auth=secret", "secret", ""],
    ["#auth=", undefined, ""],
    ["#auth=a%26b%3D%20c+d", "a&b= c+d", ""],
    ["#auth=100%", "100%", ""],
    ["#t=1m&auth=secret&tab=logcat", "secret", "#t=1m&tab=logcat"],
  ])("%s", (hash, password, rest) => {
    expect(splitAuthLink(hash)).toEqual({ password, rest })
  })
})
