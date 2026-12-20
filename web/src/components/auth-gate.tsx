import { HourglassIcon, KeyRoundIcon, LogOutIcon } from "lucide-react"
import { type FormEvent, type ReactNode, useEffect, useState } from "react"
import { type Provider, useAuth, useLogin, useLogout } from "@/api/queries"
import { ProviderIcon } from "@/components/provider-icon"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Spinner } from "@/components/ui/spinner"
import { linkedPassword } from "@/lib/auth-link"
import logo from "@/logo.svg"

export function AuthGate({ children }: { children: ReactNode }) {
  const auth = useAuth()

  if (auth.isPending) {
    return (
      <div className="grid h-dvh place-items-center">
        <Spinner className="size-6" />
      </div>
    )
  }
  if (auth.data?.identity?.pending) return <Pending name={auth.data.identity.name || auth.data.identity.user} />
  if (auth.data?.identity) return children

  return (
    <AuthCard>
      {auth.isError ? (
        <Alert variant="destructive">
          <AlertDescription>Could not reach the server: {auth.error.message}</AlertDescription>
        </Alert>
      ) : auth.data?.mode === "password" ? (
        <PasswordForm />
      ) : auth.data && auth.data.providers.length > 0 ? (
        <div className="grid gap-3">
          {auth.data.providers.map((p) => (
            <ProviderButton key={p.id} provider={p} />
          ))}
          {auth.data.mode === "users" && (
            <p className="text-muted-foreground text-xs">
              Only members of this server&apos;s organization can sign in.
            </p>
          )}
        </div>
      ) : (
        <Alert>
          <AlertDescription>
            You are not signed in. This server expects an authenticating proxy in front of it.
          </AlertDescription>
        </Alert>
      )}
    </AuthCard>
  )
}

export function AuthCard({ children }: { children: ReactNode }) {
  return (
    <div className="bg-background grid min-h-dvh place-items-center p-4">
      <div className="bg-card shadow-float grid w-full max-w-sm gap-6 rounded-3xl border p-7">
        <div className="flex items-center gap-3">
          <span className="bg-muted grid size-11 shrink-0 place-items-center rounded-xl border">
            <img src={logo} alt="" className="size-7" />
          </span>
          <div className="grid gap-0.5">
            <h1 className="text-[17px] font-semibold tracking-[-0.01em]">Holtdroid</h1>
            <p className="text-muted-foreground text-[13px]">Android sandboxes for your test builds</p>
          </div>
        </div>
        {children}
      </div>
    </div>
  )
}

function ProviderButton({ provider: p }: { provider: Provider }) {
  return (
    <Button asChild size="lg" variant="outline">
      <a href={`${p.loginUrl}?redirect=${encodeURIComponent(window.location.pathname + window.location.search)}`}>
        <ProviderIcon type={p.type} />
        Sign in with {p.name}
      </a>
    </Button>
  )
}

function Pending({ name }: { name: string }) {
  const logout = useLogout()
  return (
    <AuthCard>
      <div className="grid gap-2">
        <Badge variant="warning" className="justify-self-start">
          <HourglassIcon />
          Waiting for approval
        </Badge>
        <p className="text-muted-foreground text-sm">
          Thanks, {name}. Your account is created; an admin has to give it a role before you can launch devices. Reload
          this page once they have.
        </p>
      </div>
      <Button variant="outline" onClick={() => logout.mutate()} disabled={logout.isPending}>
        <LogOutIcon />
        Sign out
      </Button>
    </AuthCard>
  )
}

function PasswordForm() {
  const login = useLogin()
  const [password, setPassword] = useState("")
  const { mutate } = login

  useEffect(() => {
    const linked = linkedPassword()
    if (linked) mutate(linked)
  }, [mutate])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (password) login.mutate(password)
  }

  return (
    <form onSubmit={submit} className="grid gap-3">
      <div className="grid gap-2">
        <Label htmlFor="password">Password</Label>
        <Input
          id="password"
          type="password"
          autoComplete="current-password"
          autoFocus
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          aria-invalid={login.isError}
        />
        {login.isError && <p className="text-danger text-sm">{login.error.message}</p>}
      </div>
      <Button type="submit" disabled={!password || login.isPending}>
        {login.isPending ? <Spinner /> : <KeyRoundIcon />}
        Continue
      </Button>
      <p className="text-muted-foreground text-xs">
        You'll get a random animal name so others can tell sessions apart.
      </p>
    </form>
  )
}
