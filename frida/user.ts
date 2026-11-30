import Java from "frida-java-bridge"

type Level = "i" | "w" | "e"

function format(data: unknown[]) {
  return data.map((d) => (typeof d === "string" ? d : (JSON.stringify(d) ?? String(d)))).join(" ")
}

function scriptConsole(name: string) {
  const tag = `frida:${name}`.slice(0, 23)
  const emit = (level: Level, data: unknown[]) => {
    const message = format(data)
    send({ holtdroid: "console", script: name, level, message })
    if (!Java.available) {
      return
    }
    Java.perform(() => {
      const Log = Java.use("android.util.Log")
      Log[level](tag, message)
    })
  }
  return {
    log: (...data: unknown[]) => emit("i", data),
    info: (...data: unknown[]) => emit("i", data),
    debug: (...data: unknown[]) => emit("i", data),
    warn: (...data: unknown[]) => emit("w", data),
    error: (...data: unknown[]) => emit("e", data),
  }
}

// runUser evaluates a user's script in this script's runtime, so it shares
// Holtdroid's Java bridge: a second frida-java-bridge in the same process
// crashes the app.
export function runUser(name: string, source: string, params: Record<string, unknown>) {
  const console = scriptConsole(name)
  try {
    const fn = (0, eval)(`(function (console, params, Java) {\n${source}\n})`) as (
      c: typeof console,
      p: Readonly<Record<string, unknown>>,
      j: typeof Java,
    ) => void
    fn(console, Object.freeze({ ...params }), Java)
  } catch (e) {
    const error = e instanceof Error ? (e.stack ?? e.message) : String(e)
    console.error(`${name}: ${error}`)
    return { error }
  }
  return {}
}
