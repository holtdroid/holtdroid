import { UnplugIcon } from "lucide-react"
import { type FormEvent, useState } from "react"
import { toast } from "sonner"
import { type Provider, useAuth } from "@/api/queries"
import {
  type ConnectedAccount,
  type EffectiveLimits,
  roleLabel,
  useAccount,
  useDisconnectAccount,
  useRenameAccount,
} from "@/api/users"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { AccessTokensSection } from "@/components/access-tokens"
import { ListPanel, PageHeader, Panel, SectionLabel } from "@/components/page"
import { ProviderIcon } from "@/components/provider-icon"
import { UserAvatar } from "@/components/user-avatar"
import { useNow } from "@/hooks/use-now"
import { formatBytes, formatRelative, formatSpan } from "@/lib/format"

export function AccountPage() {
  const account = useAccount()
  const providers = useAuth().data?.providers ?? []
  const now = useNow(30_000)
  const data = account.data
  const user = data?.user

  return (
    <div className="h-full overflow-y-auto pb-(--dock-space)">
      <div className="mx-auto grid max-w-3xl content-start gap-6 p-4 lg:px-8 lg:py-7">
        <PageHeader
          title="Account"
          description="Your profile, the accounts you sign in with, and access tokens for tests."
        />
        {account.isError && (
          <Alert variant="destructive">
            <AlertDescription>Could not load your account: {account.error.message}</AlertDescription>
          </Alert>
        )}
        {!data || !user ? (
          <Skeleton className="h-60 rounded-2xl" />
        ) : (
          <>
            <Panel className="grid gap-4 p-5">
              <div className="flex items-center gap-3">
                <UserAvatar user={user.id} className="size-10" />
                <div className="grid min-w-0 gap-0.5">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-semibold">{user.name}</span>
                    <Badge variant={user.role === "admin" ? "violet" : user.role === "" ? "warning" : "secondary"}>
                      {roleLabel[user.role]}
                    </Badge>
                  </div>
                  <div className="text-muted-foreground flex flex-wrap gap-x-3 text-xs">
                    <span className="truncate">{user.email}</span>
                    <span>Member since {new Date(user.createdAt).toLocaleDateString()}</span>
                  </div>
                </div>
              </div>
              <NameForm key={user.name} name={user.name} />
              <div className="grid gap-2 border-t border-dashed pt-4">
                <SectionLabel>Limits</SectionLabel>
                <LimitsSummary limits={user.effective} />
              </div>
            </Panel>
            <section className="grid gap-2">
              <SectionLabel>Connected accounts</SectionLabel>
              <ListPanel>
                {data.connected.map((c) => (
                  <ConnectedRow
                    key={c.provider}
                    account={c}
                    provider={providers.find((p) => p.id === c.provider)}
                    now={now}
                    last={data.connected.length === 1}
                  />
                ))}
                {providers
                  .filter((p) => !data.connected.some((c) => c.provider === p.id))
                  .map((p) => (
                    <ConnectRow key={p.id} provider={p} />
                  ))}
              </ListPanel>
              <p className="text-muted-foreground text-xs">Any connected account signs you in to this same profile.</p>
            </section>
            <AccessTokensSection now={now} />
          </>
        )}
      </div>
    </div>
  )
}

function NameForm({ name: initial }: { name: string }) {
  const rename = useRenameAccount()
  const [name, setName] = useState(initial)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    rename.mutate(name, { onSuccess: () => toast.success("Name saved") })
  }
  return (
    <form onSubmit={submit} className="flex items-end gap-2">
      <div className="grid flex-1 gap-2">
        <Label htmlFor="account-name">Name</Label>
        <Input id="account-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
      </div>
      <Button type="submit" variant="outline" disabled={name.trim() === "" || name === initial || rename.isPending}>
        Save
      </Button>
    </form>
  )
}

export function LimitsSummary({ limits }: { limits: EffectiveLimits }) {
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm sm:grid-cols-5">
      <Limit label="Devices at once" value={limits.maxSessions > 0 ? String(limits.maxSessions) : "No limit"} />
      <Limit label="Session length" value={formatSpan(limits.maxSessionTTL)} />
      <Limit label="Recordings" value={limits.recordingsQuota > 0 ? formatBytes(limits.recordingsQuota) : "No limit"} />
      <Limit
        label="App data save"
        value={limits.appDataMaxSize > 0 ? formatBytes(limits.appDataMaxSize) : "No limit"}
      />
      <Limit label="References" value={limits.referencesQuota > 0 ? formatBytes(limits.referencesQuota) : "No limit"} />
      <Limit label="Media library" value={limits.mediaQuota > 0 ? formatBytes(limits.mediaQuota) : "No limit"} />
    </dl>
  )
}

function Limit({ label, value }: { label: string; value: string }) {
  return (
    <div className="grid">
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="font-medium tabular-nums">{value}</dd>
    </div>
  )
}

function ConnectRow({ provider: p }: { provider: Provider }) {
  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <ProviderIcon type={p.type} className="text-muted-foreground size-4 shrink-0" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="text-sm font-medium">{p.name}</span>
        <span className="text-muted-foreground text-xs">Not connected</span>
      </div>
      <Button asChild size="sm" variant="outline">
        <a href={`${p.loginUrl}?link=1&redirect=${encodeURIComponent("/account")}`}>Connect</a>
      </Button>
    </li>
  )
}

function ConnectedRow({
  account: c,
  provider,
  now,
  last,
}: {
  account: ConnectedAccount
  provider?: Provider
  now: number
  last: boolean
}) {
  const disconnect = useDisconnectAccount()
  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <ProviderIcon type={provider?.type} className="text-muted-foreground size-4 shrink-0" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="text-sm font-medium">{provider?.name ?? c.provider}</span>
        <span className="text-muted-foreground truncate text-xs">
          {c.label} · last used {formatRelative(c.lastUsedAt, now)}
        </span>
      </div>
      <Button
        size="icon"
        variant="ghost"
        aria-label="Disconnect"
        disabled={last || disconnect.isPending}
        title={last ? "Connect another account before disconnecting this one" : undefined}
        onClick={() => disconnect.mutate(c.provider, { onError: (e) => toast.error(e.message) })}
      >
        <UnplugIcon />
      </Button>
    </li>
  )
}
