import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useMemo } from "react"
import type { components as AgentSchemas } from "./agent"
import type { components } from "./schema"
import { agentClient, api, unwrap } from "./client"

type Schemas = components["schemas"]
export type Script = Schemas["Script"]
export type ScriptParam = Schemas["ScriptParam"]
export type ScriptInput = Schemas["ScriptInput"]
export type ScriptChoice = Schemas["ScriptChoice"]
export type ScriptScope = Script["scope"]
export type ScriptKind = Script["kind"]
export type MITMRule = Schemas["MITMRule"]
export type DNSRewrite = Schemas["DNSRewrite"]
export type ScriptLog = AgentSchemas["schemas"]["ScriptLog"]
export type UserScript = AgentSchemas["schemas"]["UserScript"]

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

export const kindInfo: Record<ScriptKind, { label: string; short: string; description: string }> = {
  frida: {
    label: "Frida script",
    short: "Frida",
    description: "JavaScript that hooks the app from inside its process",
  },
  mitm: {
    label: "Traffic rules",
    short: "Traffic",
    description: "Block, mock, redirect or rewrite requests in the proxy",
  },
  dns: { label: "DNS rewrites", short: "DNS", description: "Answer the device's DNS queries your way" },
}

export const rulesTemplate: MITMRule[] = [
  {
    name: "Point the app at a test host",
    enabled: true,
    match: { host: "api.example.com" },
    action: "redirect",
    to: "https://{{HOST}}",
  },
  {
    name: "Turn the beta flag on",
    enabled: true,
    match: { path: "/config*" },
    action: "replace",
    side: "response",
    find: '"beta":false',
    replace: '"beta":true',
  },
]

export const rulesTemplateParams: ScriptParam[] = [
  {
    name: "HOST",
    label: "Test host",
    type: "string",
    required: true,
    description: "Where api.example.com goes instead",
  },
]

export const dnsTemplate: DNSRewrite[] = [
  { pattern: "*.example.com", kind: "address", addresses: ["{{IP}}"], ttl: 30, enabled: true },
]

export const dnsTemplateParams: ScriptParam[] = [
  { name: "IP", label: "Server address", type: "string", required: true, description: "The IPv4 address to answer" },
]

const sessionKeys = (provider: string, id: string) => ({
  scripts: ["session-scripts", provider, id] as const,
  rules: ["session-rules", provider, id] as const,
})

export function useSessionScripts(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  return useQuery({
    queryKey: sessionKeys(provider, id).scripts,
    queryFn: () => unwrap(client.GET("/v1/scripts")),
    refetchInterval: 5000,
  })
}

export function useRunScript(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: {
      name: string
      source: string
      params?: Record<string, unknown>
      restart?: boolean
      keep?: boolean
    }) => unwrap(client.POST("/v1/scripts/run", { body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: sessionKeys(provider, id).scripts }),
  })
}

export function useSetSessionScripts(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (scripts: UserScript[]) => unwrap(client.PUT("/v1/scripts", { body: { scripts } })),
    onSuccess: (state) => qc.setQueryData(sessionKeys(provider, id).scripts, state),
  })
}

export function useSessionRules(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  return useQuery({
    queryKey: sessionKeys(provider, id).rules,
    queryFn: () => unwrap(client.GET("/v1/mitm/rules")),
  })
}

export function useSetSessionRules(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (rules: MITMRule[]) => unwrap(client.PUT("/v1/mitm/rules", { body: { rules } })),
    onSuccess: (state) => qc.setQueryData(sessionKeys(provider, id).rules, state),
  })
}
