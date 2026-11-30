import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useMemo } from "react"
import { toast } from "sonner"
import { agentClient, unwrap } from "@/api/client"

export function mitmKey(provider: string, id: string) {
  return ["mitm", provider, id]
}

export function useMITM(provider: string, id: string, enabled = true) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  return useQuery({
    queryKey: mitmKey(provider, id),
    queryFn: () => unwrap(client.GET("/v1/mitm")),
    staleTime: Infinity,
    enabled,
  })
}

export function useSetMITM(provider: string, id: string) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (inspectHttps: boolean) => unwrap(client.PUT("/v1/mitm", { body: { inspectHttps } })),
    onSuccess: (state) => qc.setQueryData(mitmKey(provider, id), state),
    onError: (e) => toast.error("Could not change HTTPS decryption", { description: e.message }),
  })
}

export function useMITMFlow(provider: string, id: string, flow: string | undefined) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  return useQuery({
    queryKey: [...mitmKey(provider, id), "flow", flow],
    queryFn: () => unwrap(client.GET("/v1/mitm/flows/{id}", { params: { path: { id: flow! } } })),
    staleTime: Infinity,
    enabled: !!flow,
    retry: false,
  })
}
