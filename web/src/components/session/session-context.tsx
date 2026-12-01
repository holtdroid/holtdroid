import { createContext, useContext, useMemo } from "react"
import { agentClient, sessionBase } from "@/api/client"

export type SessionContextValue = {
  base?: string
  watchToken?: string
  shared: boolean
}

const SessionContext = createContext<SessionContextValue>({ shared: false })

export const SessionContextProvider = SessionContext.Provider

export function useSessionContext() {
  return useContext(SessionContext)
}

export function useSessionBase(provider: string, id: string) {
  const { base } = useSessionContext()
  return base ?? sessionBase(provider, id)
}

export function useAgentClient(provider: string, id: string) {
  const base = useSessionBase(provider, id)
  return useMemo(() => agentClient(provider, id, base), [provider, id, base])
}
