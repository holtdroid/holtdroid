import Java from "frida-java-bridge"

// redroid ships without a DRM HAL, so new MediaDrm(uuid) throws
// UnsupportedSchemeException. SDKs that read MediaDrm.PROPERTY_DEVICE_UNIQUE_ID
// without catching it crash on launch. Each hook calls the real method first
// and only shims instances whose native_setup threw UnsupportedSchemeException,
// so devices with a real DRM HAL are untouched.

const PROPERTIES: Record<string, string> = {
  vendor: "Google",
  version: "16.0.0",
  description: "Widevine CDM",
  algorithms: "AES/CBC/NoPadding,HmacSHA256",
  securityLevel: "L3",
  systemId: "0",
}

function tryHook(label: string, fn: () => void) {
  try {
    fn()
  } catch (e) {
    console.warn(`drm ${label}: ${e}`)
  }
}

let cachedBytes: number[] | null = null

function deviceUniqueId() {
  if (cachedBytes === null) {
    let seed = "holtdroid-drm"
    try {
      const app = Java.use("android.app.ActivityThread").currentApplication()
      if (app) {
        const id: string | null = Java.use("android.provider.Settings$Secure").getString(
          app.getContentResolver(),
          "android_id",
        )
        if (id) seed = `holtdroid-drm:${id}`
      }
    } catch {
      // fall back to static seed
    }
    const md = Java.use("java.security.MessageDigest").getInstance("SHA-256")
    const bytes = Java.use("java.lang.String").$new(seed).getBytes("UTF-8")
    const digest: number[] = md.digest(bytes)
    cachedBytes = Array.from({ length: digest.length }, (_, i) => digest[i])
  }
  return Java.array("byte", cachedBytes)
}

export function shimMediaDrm() {
  tryHook("MediaDrm", () => {
    const MediaDrm = Java.use("android.media.MediaDrm")
    const System = Java.use("java.lang.System")
    const shimmed = new Set<number>()

    for (const ov of MediaDrm.native_setup.overloads) {
      ov.implementation = function (...args: unknown[]) {
        try {
          return ov.apply(this, args)
        } catch (e) {
          if (String(e).includes("UnsupportedSchemeException")) {
            shimmed.add(System.identityHashCode(this))
            return
          }
          throw e
        }
      }
    }

    MediaDrm.getPropertyByteArray.implementation = function (name: string) {
      if (shimmed.has(System.identityHashCode(this))) {
        return name === "deviceUniqueId" ? deviceUniqueId() : Java.array("byte", [])
      }
      return this.getPropertyByteArray(name)
    }

    MediaDrm.getPropertyString.implementation = function (name: string) {
      if (shimmed.has(System.identityHashCode(this))) {
        return PROPERTIES[name] ?? ""
      }
      return this.getPropertyString(name)
    }

    MediaDrm.setPropertyString.implementation = function (name: string, value: string) {
      if (shimmed.has(System.identityHashCode(this))) {
        return
      }
      return this.setPropertyString(name, value)
    }

    MediaDrm.setPropertyByteArray.implementation = function (name: string, value: unknown) {
      if (shimmed.has(System.identityHashCode(this))) {
        return
      }
      return this.setPropertyByteArray(name, value)
    }

    for (const ov of MediaDrm.native_release.overloads) {
      ov.implementation = function (...args: unknown[]) {
        const id = System.identityHashCode(this)
        if (shimmed.has(id)) {
          shimmed.delete(id)
          return
        }
        return ov.apply(this, args)
      }
    }
  })
}
