import Java from "frida-java-bridge"

const scope = globalThis as Record<string, unknown>
scope.Java = Java

let tag = "frida"
type Level = "i" | "w" | "e"

function format(data: unknown[]) {
  return data.map((d) => (typeof d === "string" ? d : (JSON.stringify(d) ?? String(d)))).join(" ")
}

function emit(level: Level, data: unknown[]) {
  const message = format(data)
  send({ holtdroid: "console", level, message })
  if (!Java.available) {
    return
  }
  Java.perform(() => {
    const Log = Java.use("android.util.Log")
    Log[level](tag, message)
  })
}

const scriptConsole = {
  log: (...data: unknown[]) => emit("i", data),
  info: (...data: unknown[]) => emit("i", data),
  debug: (...data: unknown[]) => emit("i", data),
  warn: (...data: unknown[]) => emit("w", data),
  error: (...data: unknown[]) => emit("e", data),
}

rpc.exports = {
  run(name: string, source: string, params: Record<string, unknown>) {
    tag = `frida:${name}`.slice(0, 23)
    scope.params = Object.freeze({ ...params })
    try {
      ;(0, eval)(`(function (console) {\n${source}\n})`)(scriptConsole)
    } catch (e) {
      emit("e", [`${name}: ${e instanceof Error ? (e.stack ?? e.message) : String(e)}`])
    }
    return {}
  },
}
