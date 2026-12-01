export const docsUrl = "https://holtdroid.dev/"

export function docsUrlWithReturn(returnUrl: string) {
  return `${docsUrl}#returnUrl=${encodeURIComponent(returnUrl)}`
}

export function openDocs() {
  window.open(docsUrlWithReturn(window.location.href), "_blank", "noopener,noreferrer")
}
