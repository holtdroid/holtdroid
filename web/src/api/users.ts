import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import type { components } from "./schema"
import { api, unwrap } from "./client"
import { keys } from "./queries"

type Schemas = components["schemas"]
export type UserView = Schemas["UserView"]
export type UserDetail = Schemas["UserDetail"]
export type UserList = Schemas["UserList"]
export type Overrides = Schemas["Overrides"]
export type EffectiveLimits = Schemas["EffectiveLimits"]
export type ConnectedAccount = Schemas["ConnectedAccount"]
export type AccessToken = Schemas["AccessToken"]
export type AccessTokenScope = AccessToken["scopes"][number]
export type NewAccessToken = Schemas["NewAccessToken"]
export type Kind = UserView["kind"]
export type Role = UserView["role"]

export const roleLabel: Record<Role, string> = { admin: "Admin", user: "User", "": "Waiting for approval" }

const userKeys = {
  account: ["account"] as const,
  tokens: (user?: string) => (user ? (["admin", "users", user, "tokens"] as const) : (["account", "tokens"] as const)),
  users: ["admin", "users"] as const,
  user: (id: string) => ["admin", "users", id] as const,
  mcpInfo: ["mcp", "info"] as const,
}

export function useMCPInfo() {
  return useQuery({ queryKey: userKeys.mcpInfo, queryFn: () => unwrap(api.GET("/api/v1/mcp/info")) })
}

export function useAccount() {
  return useQuery({ queryKey: userKeys.account, queryFn: () => unwrap(api.GET("/api/v1/account")) })
}

export function useRenameAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => unwrap(api.PATCH("/api/v1/account", { body: { name } })),
    onSuccess: (account) => {
      qc.setQueryData(userKeys.account, account)
      void qc.invalidateQueries({ queryKey: keys.auth })
    },
  })
}

export function useDisconnectAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (provider: string) =>
      unwrap(api.DELETE("/api/v1/account/identities/{provider}", { params: { path: { provider } } })),
    onSuccess: (account) => qc.setQueryData(userKeys.account, account),
  })
}

// With user, an admin manages that user's tokens; without, the caller's own.
export function useAccessTokens(user?: string) {
  return useQuery({
    queryKey: userKeys.tokens(user),
    queryFn: () =>
      user
        ? unwrap(api.GET("/api/v1/admin/users/{id}/tokens", { params: { path: { id: user } } }))
        : unwrap(api.GET("/api/v1/account/tokens")),
  })
}

export function useCreateAccessToken(user?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: NewAccessToken) =>
      user
        ? unwrap(api.POST("/api/v1/admin/users/{id}/tokens", { params: { path: { id: user } }, body }))
        : unwrap(api.POST("/api/v1/account/tokens", { body })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: userKeys.tokens(user) }),
  })
}

export function useRevokeAccessToken(user?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) =>
      user
        ? unwrap(api.DELETE("/api/v1/admin/users/{id}/tokens/{token}", { params: { path: { id: user, token: id } } }))
        : unwrap(api.DELETE("/api/v1/account/tokens/{id}", { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: userKeys.tokens(user) }),
  })
}

export function useUsers() {
  return useQuery({ queryKey: userKeys.users, queryFn: () => unwrap(api.GET("/api/v1/admin/users")) })
}

export function useUser(id: string | undefined) {
  return useQuery({
    queryKey: userKeys.user(id ?? ""),
    queryFn: () => unwrap(api.GET("/api/v1/admin/users/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: !!id,
  })
}

function useUserMutation<T>(fn: (input: T) => Promise<UserDetail | undefined>) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: (detail) => {
      if (detail) qc.setQueryData(userKeys.user(detail.id), detail)
      void qc.invalidateQueries({ queryKey: userKeys.users })
    },
  })
}

export function useCreateUser() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { kind: Kind; name: string; email?: string; role: Role; limits?: Overrides }) =>
      unwrap(api.POST("/api/v1/admin/users", { body })),
    onSuccess: (created) => {
      qc.setQueryData(userKeys.user(created.id), created)
      void qc.invalidateQueries({ queryKey: userKeys.users })
    },
  })
}

export function useUpdateUser() {
  return useUserMutation((input: { id: string; name: string; email: string; role: Role; limits: Overrides }) =>
    unwrap(
      api.PUT("/api/v1/admin/users/{id}", {
        params: { path: { id: input.id } },
        body: { name: input.name, email: input.email, role: input.role, limits: input.limits },
      }),
    ),
  )
}

export function useDeleteUser() {
  return useUserMutation(async (id: string) => {
    await unwrap(api.DELETE("/api/v1/admin/users/{id}", { params: { path: { id } } }))
    return undefined
  })
}
