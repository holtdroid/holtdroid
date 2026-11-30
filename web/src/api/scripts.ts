import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import type { components } from "./schema"
import { api, unwrap } from "./client"

type Schemas = components["schemas"]
export type Script = Schemas["Script"]
export type ScriptParam = Schemas["ScriptParam"]
export type ScriptInput = Schemas["ScriptInput"]
export type ScriptChoice = Schemas["ScriptChoice"]
export type ScriptScope = Script["scope"]

const scriptKeys = { all: ["scripts"] as const }

export function useScripts(enabled = true) {
  return useQuery({
    queryKey: scriptKeys.all,
    queryFn: () => unwrap(api.GET("/api/v1/scripts")),
    staleTime: 30_000,
    retry: false,
    enabled,
  })
}

export function useSaveScript() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, body }: { id?: string; body: ScriptInput }) =>
      id
        ? unwrap(api.PUT("/api/v1/scripts/{id}", { params: { path: { id } }, body }))
        : unwrap(api.POST("/api/v1/scripts", { body })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: scriptKeys.all }),
  })
}

export function useDeleteScript() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/api/v1/scripts/{id}", { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: scriptKeys.all }),
  })
}

export const scriptTemplate = `// Runs inside the app before it starts, like frida -f <package> -l script.js.
// Java is ready to use; values you declare under Parameters are in params.
Java.perform(function () {
  var WebView = Java.use('android.webkit.WebView');

  WebView.setWebContentsDebuggingEnabled(true);

  WebView.loadUrl.overload('java.lang.String', 'java.util.Map').implementation =
    function (url, headers) {
      console.log('[loadUrl] ' + url + '  ->  ' + params.MY_URL);
      return this.loadUrl(params.MY_URL, headers);
    };
});
`

export const templateParams: ScriptParam[] = [
  {
    name: "MY_URL",
    label: "Page URL",
    type: "string",
    required: true,
    description: "The address every loadUrl opens instead",
  },
]
