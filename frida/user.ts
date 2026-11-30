import Java from "frida-java-bridge"

const scope = globalThis as Record<string, unknown>
scope.Java = Java

let tag = "frida"

function logcat(level: "i" | "w" | "e", message: string) {
  if (!Java.available) {
    return
  }
  Java.perform(() => {
    const Log = Java.use("android.util.Log")
    Log[level](tag, message)
  })
}

function format(data: unknown[]) {
  return data.map((d) => (typeof d === "string" ? d : (JSON.stringify(d) ?? String(d)))).join(" ")
}

const original = { log: console.log, warn: console.warn, error: console.error }
console.log = (...data: unknown[]) => {
  original.log(...data)
  logcat("i", format(data))
}
console.warn = (...data: unknown[]) => {
  original.warn(...data)
  logcat("w", format(data))
}
console.error = (...data: unknown[]) => {
  original.error(...data)
  logcat("e", format(data))
}

rpc.exports = {
  run(name: string, source: string, params: Record<string, unknown>) {
    tag = `frida:${name}`.slice(0, 23)
    scope.params = Object.freeze({ ...params })
    try {
      ;(0, eval)(source)
    } catch (e) {
      console.error(`${name}: ${e instanceof Error ? (e.stack ?? e.message) : String(e)}`)
    }
    return {}
  },
}
