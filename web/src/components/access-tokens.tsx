import { KeyRoundIcon, PlusIcon, Trash2Icon } from "lucide-react"
import { type FormEvent, useState } from "react"
import { toast } from "sonner"
import {
  type AccessToken,
  type AccessTokenScope,
  type NewAccessToken,
  useAccessTokens,
  useCreateAccessToken,
  useRevokeAccessToken,
} from "@/api/users"
import { CopyBlock } from "@/components/copy-button"
import { ListPanel, SectionLabel } from "@/components/page"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { formatRelative } from "@/lib/format"

const scopeInfo: Record<AccessTokenScope, { label: string; description: string }> = {
  api: { label: "API", description: "The portal API and live sessions." },
  webdriver: { label: "WebDriver", description: "Selenium and Selenide tests through /wd/hub." },
  mcp: { label: "MCP", description: "AI coding agents at /api/v1/mcp and DevTools handoff." },
}

const expiries: { days: NewAccessToken["expiresInDays"]; label: string }[] = [
  { days: 30, label: "30 days" },
  { days: 90, label: "90 days" },
  { days: 365, label: "1 year" },
  { days: 0, label: "Never" },
]

// Without user it manages the caller's own tokens; with user, an admin's view
// of that user's, where only technical accounts get new ones.
export function AccessTokensSection({
  now,
  user,
  canCreate = true,
  hideEmpty = false,
  defaultScopes = ["webdriver"],
  onCreated,
}: {
  now: number
  user?: string
  canCreate?: boolean
  hideEmpty?: boolean
  defaultScopes?: AccessTokenScope[]
  onCreated?: (secret: string) => void
}) {
  const tokens = useAccessTokens(user)
  const items = tokens.data?.items ?? []
  if (hideEmpty && items.length === 0 && !tokens.isError) return null
  return (
    <section className="grid gap-2">
      <div className="flex items-center justify-between gap-2">
        <div className="grid gap-1">
          <SectionLabel>Access tokens</SectionLabel>
          <p className="text-muted-foreground text-sm">
            {user && !canCreate
              ? "Tokens this user made for scripts and test runs. Revoke one that leaked."
              : "For AI agents (MCP) and test runs without a browser: send one as a bearer token, or as the password in the WebDriver URL."}
          </p>
        </div>
        {canCreate && <NewToken user={user} defaultScopes={defaultScopes} onCreated={onCreated} />}
      </div>
      {tokens.isError && (
        <Alert variant="destructive">
          <AlertDescription>Could not load the tokens: {tokens.error.message}</AlertDescription>
        </Alert>
      )}
      {items.length > 0 && (
        <ListPanel>
          {items.map((t) => (
            <TokenRow key={t.id} token={t} now={now} user={user} />
          ))}
        </ListPanel>
      )}
    </section>
  )
}

function NewToken({
  user,
  defaultScopes,
  onCreated,
}: {
  user?: string
  defaultScopes: AccessTokenScope[]
  onCreated?: (secret: string) => void
}) {
  const create = useCreateAccessToken(user)
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [scopes, setScopes] = useState<AccessTokenScope[]>(defaultScopes)
  const [days, setDays] = useState<NewAccessToken["expiresInDays"]>(90)
  const secret = create.data?.secret

  const close = (next: boolean) => {
    setOpen(next)
    if (!next) {
      setName("")
      setScopes(defaultScopes)
      setDays(90)
      create.reset()
    }
  }
  const toggle = (scope: AccessTokenScope, on: boolean) =>
    setScopes((s) => (on ? [...s.filter((x) => x !== scope), scope] : s.filter((x) => x !== scope)))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate({ name, scopes, expiresInDays: days }, { onSuccess: (res) => onCreated?.(res.secret) })
  }

  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)}>
        <PlusIcon />
        New token
      </Button>
      <Dialog open={open} onOpenChange={close}>
        <DialogContent>
          {secret ? (
            <div className="grid gap-4">
              <DialogHeader>
                <DialogTitle>Copy the token</DialogTitle>
                <DialogDescription>
                  It is shown only now. Keep it in your CI secrets; if it leaks, revoke it here.
                </DialogDescription>
              </DialogHeader>
              <CopyBlock text={secret} />
              <DialogFooter>
                <Button onClick={() => close(false)}>Done</Button>
              </DialogFooter>
            </div>
          ) : (
            <form onSubmit={submit} className="grid gap-4">
              <DialogHeader>
                <DialogTitle>New access token</DialogTitle>
                <DialogDescription>
                  {user ? "It acts as this account" : "It acts as you"} within the scopes you pick.
                </DialogDescription>
              </DialogHeader>
              <div className="grid gap-2">
                <Label htmlFor="token-name">Name</Label>
                <Input
                  id="token-name"
                  placeholder="e.g. GitLab CI, QA suite"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  maxLength={100}
                  autoFocus
                />
              </div>
              <div className="grid gap-3">
                <Label>Scopes</Label>
                {(Object.keys(scopeInfo) as AccessTokenScope[]).map((scope) => (
                  <div key={scope} className="flex items-start gap-3">
                    <Checkbox
                      id={`token-scope-${scope}`}
                      checked={scopes.includes(scope)}
                      onCheckedChange={(v) => toggle(scope, v === true)}
                      className="mt-0.5"
                    />
                    <div className="grid gap-1">
                      <Label htmlFor={`token-scope-${scope}`}>{scopeInfo[scope].label}</Label>
                      <p className="text-muted-foreground text-sm">{scopeInfo[scope].description}</p>
                    </div>
                  </div>
                ))}
              </div>
              <div className="grid gap-2">
                <Label htmlFor="token-expiry">Expires</Label>
                <Select
                  value={String(days)}
                  onValueChange={(v) => setDays(Number(v) as NewAccessToken["expiresInDays"])}
                >
                  <SelectTrigger id="token-expiry" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {expiries.map((e) => (
                      <SelectItem key={e.days} value={String(e.days)}>
                        {e.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <p className="text-muted-foreground text-xs">
                A token never reaches account settings, other tokens or the browser ADB shell.
              </p>
              {create.isError && <p className="text-destructive text-sm">{create.error.message}</p>}
              <DialogFooter>
                <Button type="submit" disabled={name.trim() === "" || scopes.length === 0 || create.isPending}>
                  {create.isPending ? <Spinner /> : <KeyRoundIcon />}
                  Create token
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}

function TokenRow({ token: t, now, user }: { token: AccessToken; now: number; user?: string }) {
  const revoke = useRevokeAccessToken(user)
  const expired = t.expiresAt !== undefined && new Date(t.expiresAt).getTime() <= now
  const expiry = !t.expiresAt
    ? "never expires"
    : expired
      ? `expired ${formatRelative(t.expiresAt, now)}`
      : `expires ${formatRelative(t.expiresAt, now)}`
  return (
    <li className="flex flex-wrap items-center gap-3 px-4 py-3">
      <KeyRoundIcon className="text-muted-foreground size-4 shrink-0" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <span className="truncate">{t.name}</span>
          {t.scopes.map((s) => (
            <Badge key={s} variant="secondary">
              {scopeInfo[s].label}
            </Badge>
          ))}
          {expired && <Badge variant="warning">expired</Badge>}
        </div>
        <div className="text-muted-foreground text-xs">
          Created {formatRelative(t.createdAt, now)} · {expiry}
          {t.lastUsedAt ? ` · last used ${formatRelative(t.lastUsedAt, now)}` : " · never used"}
        </div>
      </div>
      <Button
        size="icon"
        variant="ghost"
        aria-label="Revoke"
        disabled={revoke.isPending}
        onClick={() =>
          revoke.mutate(t.id, {
            onSuccess: () => toast.success(`Token “${t.name}” revoked`),
            onError: (e) => toast.error(e.message),
          })
        }
      >
        <Trash2Icon />
      </Button>
    </li>
  )
}
