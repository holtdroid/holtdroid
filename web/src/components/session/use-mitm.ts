import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { unwrap } from "@/api/client"
import { useAgentClient, useSessionBase } from "@/components/session/session-context"

export function mitmKey(provider: string, id: string, base?: string) {
  return ["mitm", base ?? provider, id]
}

export function useMITM(provider: string, id: string, enabled = true) {
  const base = useSessionBase(provider, id)
  const client = useAgentClient(provider, id)
  return useQuery({
    queryKey: mitmKey(provider, id, base),
    queryFn: () => unwrap(client.GET("/v1/mitm")),
    staleTime: Infinity,
    enabled,
  })
}

export function useSetMITM(provider: string, id: string) {
  const base = useSessionBase(provider, id)
  const client = useAgentClient(provider, id)
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (inspectHttps: boolean) => unwrap(client.PUT("/v1/mitm", { body: { inspectHttps } })),
    onSuccess: (state) => qc.setQueryData(mitmKey(provider, id, base), state),
    onError: (e) => toast.error("Could not change HTTPS decryption", { description: e.message }),
  })
}

export function useMITMFlow(provider: string, id: string, flow: string | undefined) {
  const base = useSessionBase(provider, id)
  const client = useAgentClient(provider, id)
  return useQuery({
    queryKey: [...mitmKey(provider, id, base), "flow", flow],
    queryFn: () => unwrap(client.GET("/v1/mitm/flows/{id}", { params: { path: { id: flow! } } })),
    staleTime: Infinity,
    enabled: !!flow,
    retry: false,
  })
}
