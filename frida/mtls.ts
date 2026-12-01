import Java from "frida-java-bridge"

// When HTTPS decryption is on, go-mitmproxy terminates TLS from the app and
// opens its own upstream connection, so it has no client certificate for mTLS
// servers. captureClientCerts() observes the decrypted PrivateKey and
// X509Certificate[] the app hands to SSLContext.init or ClientCertRequest and
// forwards them to the agent's MITM proxy over Frida's send channel.

const KEY_TYPES = ["RSA", "EC", "EC_EC", "EC_RSA", "DSA"]
const BASE64_NO_WRAP = 2

function tryHook(label: string, fn: () => void) {
  try {
    fn()
  } catch (e) {
    console.warn(`mtls ${label}: ${e}`)
  }
}

export function captureClientCerts() {
  const seen = new Set<string>()

  const emitPair = (rawKey: Java.Wrapper | null, chain: Java.Wrapper | null) => {
    if (!rawKey || !chain || chain.length === 0) return
    const Key = Java.use("java.security.Key")
    const Cert = Java.use("java.security.cert.Certificate")
    const Base64 = Java.use("android.util.Base64")

    const keyDer = Java.cast(rawKey, Key).getEncoded()
    if (!keyDer || keyDer.length === 0) return

    const certs: string[] = []
    for (let i = 0; i < chain.length; i++) {
      if (!chain[i]) continue
      const der = Java.cast(chain[i], Cert).getEncoded()
      if (!der || der.length === 0) continue
      certs.push(String(Base64.encodeToString(der, BASE64_NO_WRAP)))
    }
    if (certs.length === 0 || seen.has(certs[0])) return
    seen.add(certs[0])

    const key = String(Base64.encodeToString(keyDer, BASE64_NO_WRAP))
    send({ holtdroid: "clientCert", key, certs })
  }

  tryHook("SSLContext.init", () => {
    const SSLContext = Java.use("javax.net.ssl.SSLContext")
    const X509KM = Java.use("javax.net.ssl.X509KeyManager")
    const init = SSLContext.init.overload(
      "[Ljavax.net.ssl.KeyManager;",
      "[Ljavax.net.ssl.TrustManager;",
      "java.security.SecureRandom",
    )
    init.implementation = function (kms: Java.Wrapper | null, tms: Java.Wrapper | null, sr: Java.Wrapper | null) {
      if (kms && kms.length > 0) {
        for (let i = 0; i < kms.length; i++) {
          if (!kms[i]) continue
          try {
            const km = Java.cast(kms[i], X509KM)
            for (const keyType of KEY_TYPES) {
              const aliases = km.getClientAliases(keyType, null)
              if (!aliases) continue
              for (let j = 0; j < aliases.length; j++) {
                const alias = String(aliases[j])
                emitPair(km.getPrivateKey(alias), km.getCertificateChain(alias))
              }
            }
          } catch {
            // non-X509KeyManager or unexportable key
          }
        }
      }
      return init.call(this, kms, tms, sr)
    }
  })

  tryHook("ClientCertRequest.proceed", () => {
    const Req = Java.use("android.webkit.ClientCertRequest")
    const proceed = Req.proceed.overload("java.security.PrivateKey", "[Ljava.security.cert.X509Certificate;")
    proceed.implementation = function (key: Java.Wrapper | null, chain: Java.Wrapper | null) {
      try {
        emitPair(key, chain)
      } catch {
        // ignore unexportable keys
      }
      return proceed.call(this, key, chain)
    }
  })
}
