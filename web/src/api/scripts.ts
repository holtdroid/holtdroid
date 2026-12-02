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
export type AutomationScript = AgentSchemas["schemas"]["AutomationScript"]
export type AutomationState = AgentSchemas["schemas"]["AutomationState"]

const scriptKeys = {
  all: ["scripts"] as const,
  list: (pkg?: string) => (pkg ? (["scripts", pkg] as const) : (["scripts"] as const)),
}

export function scriptMatchesApp(apps: string[] | undefined, pkg: string | undefined) {
  if (!pkg || !apps || apps.length === 0) return true
  return apps.includes(pkg)
}

export function useScripts(enabled = true, pkg?: string) {
  return useQuery({
    queryKey: scriptKeys.list(pkg),
    queryFn: () => unwrap(api.GET("/api/v1/scripts", { params: { query: pkg ? { package: pkg } : undefined } })),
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

export const automationTemplate = `// Runs in the session agent without modifying the APK or needing Frida.
// onStart runs when the app launches (or when you click Run now);
// watch() runs in the background while the app stays open.
watch('dismiss-notifications', {
  scope: 'system',
  textAny: ['Allow notifications', 'While using the app', 'Allow'],
}, function ({ ui, log }) {
  ui.dismissIf({ text: 'While using the app' }) || ui.dismissIf({ text: 'Allow' });
  log('dismissed system permission prompt');
});

function onStart({ ui, params, log }) {
  log('running automation for ' + (params.EMAIL || 'guest'));
  if (ui.exists({ text: 'Sign in' })) {
    ui.tap({ text: 'Sign in' });
  }
}
`

export const automationTemplateParams: ScriptParam[] = [
  {
    name: "EMAIL",
    label: "Test account",
    type: "string",
    required: false,
    description: "Optional credential passed into params.EMAIL",
  },
]

export const kindInfo: Record<ScriptKind, { label: string; short: string; description: string }> = {
  frida: {
    label: "Frida script",
    short: "Frida",
    description: "JavaScript that hooks the app from inside its process",
  },
  automation: {
    label: "JS automation",
    short: "Automation",
    description: "JavaScript onStart hooks and background UI/WebView watchers",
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
  automation: ["session-automation", provider, id] as const,
  scriptLogs: ["session-script-logs", provider, id] as const,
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

export function useSessionAutomation(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  return useQuery({
    queryKey: sessionKeys(provider, id).automation,
    queryFn: () => unwrap(client.GET("/v1/scripts/automation")),
    refetchInterval: 4000,
  })
}

export function useSetSessionAutomation(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { scripts: AutomationScript[]; paused?: boolean }) =>
      unwrap(client.PUT("/v1/scripts/automation", { body })),
    onSuccess: (state) => qc.setQueryData(sessionKeys(provider, id).automation, state),
  })
}

export function useRunAutomation(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: {
      name: string
      source: string
      params?: Record<string, unknown>
      restart?: boolean
      keep?: boolean
      watchers?: boolean
    }) => unwrap(client.POST("/v1/scripts/automation/run", { body })),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: sessionKeys(provider, id).automation })
      void qc.invalidateQueries({ queryKey: sessionKeys(provider, id).scriptLogs })
    },
  })
}

export function useScriptLogs(provider: string, id: string, enabled = true, limit = 80) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  return useQuery({
    queryKey: sessionKeys(provider, id).scriptLogs,
    queryFn: () => unwrap(client.GET("/v1/scripts/logs", { params: { query: { limit } } })),
    refetchInterval: enabled ? 2500 : false,
    enabled,
  })
}
