import { useNavigate, useSearch } from "@tanstack/react-router"
import { BotIcon, CheckIcon, Trash2Icon, UserPlusIcon } from "lucide-react"
import { type FormEvent, useState } from "react"
import { toast } from "sonner"
import {
  type EffectiveLimits,
  type Overrides,
  type Role,
  roleLabel,
  type UserDetail,
  type UserView,
  useCreateUser,
  useDeleteUser,
  useUpdateUser,
  useUser,
  useUsers,
} from "@/api/users"
import { AccessTokensSection } from "@/components/access-tokens"
import { EmptyPanel, ListPanel, PageHeader, SectionLabel } from "@/components/page"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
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
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { UserAvatar } from "@/components/user-avatar"
import { useNow } from "@/hooks/use-now"
import { formatBytes, formatRelative, formatSpan } from "@/lib/format"

const PENDING = "pending"
const toSelect = (role: Role) => role || PENDING
const fromSelect = (value: string): Role => (value === PENDING ? "" : (value as Role))
const GiB = 1 << 30
const MiB = 1 << 20

export function validateUsersSearch(search: Record<string, unknown>): { user?: string } {
  return typeof search.user === "string" && search.user !== "" ? { user: search.user } : {}
}

export function UsersPage() {
  const list = useUsers()
  const now = useNow(30_000)
  const selected = useSearch({ from: "/_portal/users" }).user
  const navigate = useNavigate({ from: "/users" })
  const setSelected = (user?: string) => void navigate({ search: user ? { user } : {} })
  const people = list.data?.items.filter((u) => u.kind !== "technical") ?? []
  const technical = list.data?.items.filter((u) => u.kind === "technical") ?? []
  const pending = people.filter((u) => u.role === "").length

  return (
    <div className="h-full overflow-y-auto pb-(--dock-space)">
      <Tabs defaultValue="users" className="mx-auto grid max-w-5xl content-start gap-5 p-4 lg:px-8 lg:py-7">
        <PageHeader
          title="Users"
          meta="Admins only"
          description={
            <>
              Members of your organization get an account the first time they sign in. Add someone beforehand to choose
              their role and limits.
              {list.data && list.data.allowedDomains.length > 0 && (
                <> Only addresses at {list.data.allowedDomains.join(", ")} may sign up.</>
              )}
            </>
          }
        >
          <TabsList>
            <TabsTrigger value="users">
              Users
              {list.data && <Count n={people.length} />}
              {pending > 0 && <Badge variant="warning">{pending} waiting</Badge>}
            </TabsTrigger>
            <TabsTrigger value="technical">
              Technical accounts
              {list.data && <Count n={technical.length} />}
            </TabsTrigger>
          </TabsList>
        </PageHeader>
        {list.isError && (
          <Alert variant="destructive">
            <AlertDescription>Could not load users: {list.error.message}</AlertDescription>
          </Alert>
        )}
        <TabsContent value="users" className="grid gap-3">
          <div className="flex items-center justify-between gap-2">
            <p className="text-muted-foreground text-sm">
              Someone you add joins their account by the email their provider verified.
            </p>
            <NewUser onOpen={setSelected} />
          </div>
          {list.isPending ? (
            <Skeleton className="h-60 rounded-2xl" />
          ) : (
            <ListPanel>
              {people.map((u) => (
                <UserRow key={u.id} user={u} now={now} onOpen={() => setSelected(u.id)} />
              ))}
            </ListPanel>
          )}
        </TabsContent>
        <TabsContent value="technical" className="grid gap-3">
          <div className="flex items-center justify-between gap-2">
            <p className="text-muted-foreground text-sm">
              For CI suites and WebDriver runs: they never sign in and work only through the access tokens you issue on
              their page.
            </p>
            <NewTechnical onOpen={setSelected} />
          </div>
          {list.isPending ? (
            <Skeleton className="h-32 rounded-2xl" />
          ) : technical.length === 0 ? (
            <EmptyPanel>No technical accounts yet.</EmptyPanel>
          ) : (
            <ListPanel>
              {technical.map((u) => (
                <UserRow key={u.id} user={u} now={now} onOpen={() => setSelected(u.id)} />
              ))}
            </ListPanel>
          )}
        </TabsContent>
      </Tabs>
      <Sheet open={!!selected} onOpenChange={(open) => !open && setSelected(undefined)}>
        <SheetContent className="w-full overflow-y-auto sm:max-w-lg">
          {selected && list.data && (
            <UserSheet id={selected} defaults={list.data.defaults} now={now} onDeleted={() => setSelected(undefined)} />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}

function RoleBadge({ role }: { role: Role }) {
  return (
    <Badge variant={role === "" ? "warning" : role === "admin" ? "violet" : "secondary"} dot={role === ""}>
      {roleLabel[role]}
    </Badge>
  )
}

const roleHint: Record<Role, string> = {
  user: "Launches devices.",
  admin: "Also manages users, inventory and the audit log.",
  "": "Signed in, but can't use the portal until approved.",
}

function TechnicalBadge() {
  return (
    <Badge variant="info">
      <BotIcon />
      Technical
    </Badge>
  )
}

function Count({ n }: { n: number }) {
  return (
    <span className="border-border text-muted-foreground inline-grid h-[18px] min-w-[18px] place-items-center rounded-full border px-1.5 text-[11px] tabular-nums">
      {n}
    </span>
  )
}

function UserRow({ user: u, now, onOpen }: { user: UserView; now: number; onOpen: () => void }) {
  const update = useUpdateUser()
  const technical = u.kind === "technical"
  return (
    <li className="flex flex-wrap items-center gap-3 px-4 py-3">
      <button type="button" onClick={onOpen} className="flex min-w-0 flex-1 items-center gap-3 text-left">
        <UserAvatar user={u.id} className="size-8" />
        <div className="grid min-w-0 gap-0.5">
          <div className="flex items-center gap-2 text-sm">
            <span className="truncate font-medium">{u.name}</span>
            <RoleBadge role={u.role} />
            {technical && <TechnicalBadge />}
          </div>
          <div className="text-muted-foreground flex flex-wrap gap-x-3 text-xs">
            {technical ? (
              <span>access tokens only</span>
            ) : (
              <>
                {u.email && <span className="truncate">{u.email}</span>}
                <span>
                  {u.identities} connected account{u.identities === 1 ? "" : "s"}
                </span>
              </>
            )}
            <span>
              {u.lastSeenAt
                ? `seen ${formatRelative(u.lastSeenAt, now)}`
                : technical
                  ? "never used"
                  : "never signed in"}
            </span>
          </div>
        </div>
      </button>
      {u.role === "" && (
        <Button
          size="sm"
          disabled={update.isPending}
          onClick={() =>
            update.mutate(
              { id: u.id, name: u.name, email: u.email, role: "user", limits: u.limits },
              {
                onSuccess: () => toast.success(`${u.name} can now launch devices`),
                onError: (e) => toast.error(e.message),
              },
            )
          }
        >
          <CheckIcon />
          Approve
        </Button>
      )}
    </li>
  )
}

type LimitField = { key: keyof Overrides; label: string; unit: string; scale: number }

const limitFields: LimitField[] = [
  { key: "maxSessions", label: "Devices at once", unit: "", scale: 1 },
  { key: "maxSessionTTL", label: "Session length", unit: "hours", scale: 3600 },
  { key: "recordingsQuota", label: "Recordings quota", unit: "GiB", scale: GiB },
  { key: "appDataMaxSize", label: "App data save size", unit: "MiB", scale: MiB },
  { key: "referencesQuota", label: "Pixel perfect references", unit: "MiB", scale: MiB },
  { key: "mediaQuota", label: "Media library", unit: "GiB", scale: GiB },
]

function describeDefault(key: keyof Overrides, d: EffectiveLimits) {
  if (key === "maxSessionTTL") return formatSpan(d.maxSessionTTL)
  const v = d[key]
  if (v <= 0) return "no limit"
  return key === "maxSessions" ? String(v) : formatBytes(v)
}

function UserSheet({
  id,
  defaults,
  now,
  onDeleted,
}: {
  id: string
  defaults: Record<string, EffectiveLimits>
  now: number
  onDeleted: () => void
}) {
  const user = useUser(id)
  if (!user.data) {
    return user.isError ? (
      <Alert variant="destructive" className="m-4">
        <AlertDescription>{user.error.message}</AlertDescription>
      </Alert>
    ) : (
      <Skeleton className="m-4 h-80" />
    )
  }
  return <UserEditor key={user.data.id} user={user.data} defaults={defaults} now={now} onDeleted={onDeleted} />
}

function UserEditor({
  user,
  defaults,
  now,
  onDeleted,
}: {
  user: UserDetail
  defaults: Record<string, EffectiveLimits>
  now: number
  onDeleted: () => void
}) {
  const update = useUpdateUser()
  const technical = user.kind === "technical"
  const [name, setName] = useState(user.name)
  const [email, setEmail] = useState(user.email)
  const [role, setRole] = useState<Role>(user.role)
  const [limits, setLimits] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      limitFields.map((f) => {
        const v = user.limits[f.key]
        return [f.key, v === undefined || v === null ? "" : String(v / f.scale)]
      }),
    ),
  )
  const roleDefaults = defaults[role || "user"] ?? defaults.user

  const save = (e: FormEvent) => {
    e.preventDefault()
    const overrides: Overrides = {}
    for (const f of limitFields) {
      const raw = limits[f.key]?.trim()
      if (raw) overrides[f.key] = Math.round(Number(raw) * f.scale)
    }
    update.mutate(
      { id: user.id, name, email, role, limits: overrides },
      { onSuccess: () => toast.success("Saved"), onError: (err) => toast.error(err.message) },
    )
  }

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-6 p-4">
      <SheetHeader className="p-0">
        <SheetTitle className="flex items-center gap-2">
          {user.name}
          {technical && <TechnicalBadge />}
        </SheetTitle>
        <SheetDescription>
          {technical ? "Created" : "Joined"} {new Date(user.createdAt).toLocaleDateString()} ·{" "}
          {user.lastSeenAt
            ? `seen ${formatRelative(user.lastSeenAt, now)}`
            : technical
              ? "never used"
              : "never signed in"}{" "}
          · {user.sessions} device{user.sessions === 1 ? "" : "s"} running
        </SheetDescription>
      </SheetHeader>

      <form onSubmit={save} className="grid min-w-0 gap-4">
        <div className="grid gap-2">
          <Label htmlFor="user-name">Name</Label>
          <Input id="user-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
        </div>
        {!technical && (
          <div className="grid gap-2">
            <Label htmlFor="user-email">Email</Label>
            <Input id="user-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
          </div>
        )}
        <div className="grid gap-2">
          <Label>Role</Label>
          <Select value={toSelect(role)} onValueChange={(v) => setRole(fromSelect(v))}>
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="user">User</SelectItem>
              <SelectItem value="admin">Admin</SelectItem>
              {!technical && <SelectItem value={PENDING}>Waiting for approval</SelectItem>}
            </SelectContent>
          </Select>
          <p className="text-muted-foreground text-xs">{roleHint[role]}</p>
        </div>
        <div className="grid gap-2">
          <SectionLabel>Limits</SectionLabel>
          <p className="text-muted-foreground -mt-1 text-xs">
            Leave empty for the {roleLabel[role || "user"].toLowerCase()} default. 0 means no limit, except for the
            session length.
          </p>
          <div className="grid grid-cols-2 gap-3">
            {limitFields.map((f) => (
              <div key={f.key} className="grid gap-1">
                <Label htmlFor={`limit-${f.key}`} className="text-xs font-normal">
                  {f.label}
                  {f.unit && <span className="text-muted-foreground"> ({f.unit})</span>}
                </Label>
                <Input
                  id={`limit-${f.key}`}
                  type="number"
                  min={0}
                  step="any"
                  placeholder={roleDefaults ? describeDefault(f.key, roleDefaults) : ""}
                  value={limits[f.key] ?? ""}
                  onChange={(e) => setLimits({ ...limits, [f.key]: e.target.value })}
                />
              </div>
            ))}
          </div>
        </div>
        <Button
          type="submit"
          disabled={
            update.isPending || name.trim() === "" || (!technical && email !== user.email && !email.includes("@"))
          }
        >
          Save changes
        </Button>
      </form>

      {technical ? (
        <AccessTokensSection now={now} user={user.id} />
      ) : (
        <>
          <section className="grid gap-2">
            <SectionLabel>Connected accounts</SectionLabel>
            {user.connected.length === 0 ? (
              <p className="text-muted-foreground text-sm">None yet: the first sign-in with this email connects one.</p>
            ) : (
              <ul className="divide-y divide-dashed rounded-xl border">
                {user.connected.map((c) => (
                  <li key={c.provider} className="grid min-w-0 px-3 py-2 text-sm">
                    <span className="truncate">
                      {c.provider} · {c.label}
                    </span>
                    <span className="text-muted-foreground text-xs">used {formatRelative(c.lastUsedAt, now)}</span>
                  </li>
                ))}
              </ul>
            )}
          </section>
          <AccessTokensSection now={now} user={user.id} canCreate={false} hideEmpty />
        </>
      )}

      <DeleteUser user={user} onDeleted={onDeleted} />
    </div>
  )
}

function DeleteUser({ user, onDeleted }: { user: UserDetail; onDeleted: () => void }) {
  const remove = useDeleteUser()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button variant="outline" className="text-destructive" onClick={() => setOpen(true)}>
        <Trash2Icon />
        Delete user
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete {user.name}?</DialogTitle>
            <DialogDescription>
              {user.kind === "technical"
                ? "Its access tokens stop working at once."
                : "Their access tokens are removed and they are signed out. A member of your organization can sign in again and gets a new account."}{" "}
              Devices they run keep going until stopped or reaped; their recordings and app data stay until they expire.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              disabled={remove.isPending}
              onClick={() =>
                remove.mutate(user.id, {
                  onSuccess: () => {
                    setOpen(false)
                    onDeleted()
                  },
                  onError: (e) => toast.error(e.message),
                })
              }
            >
              Delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function NewUser({ onOpen }: { onOpen: (id: string) => void }) {
  const create = useCreateUser()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [email, setEmail] = useState("")
  const [role, setRole] = useState<Role>("user")

  const start = () => {
    create.reset()
    setName("")
    setEmail("")
    setOpen(true)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate(
      { kind: "person", name, email, role },
      {
        onSuccess: (made) => {
          setOpen(false)
          onOpen(made.id)
        },
      },
    )
  }

  return (
    <>
      <Button size="sm" onClick={start}>
        <UserPlusIcon />
        New user
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="grid-cols-[minmax(0,1fr)]">
          <DialogHeader>
            <DialogTitle>New user</DialogTitle>
            <DialogDescription>
              They still sign in through your organization&apos;s provider; the email has to match the one it verified.
            </DialogDescription>
          </DialogHeader>
          <form id="new-user" onSubmit={submit} className="grid gap-4">
            <div className="grid gap-2">
              <Label htmlFor="new-user-name">Name</Label>
              <Input id="new-user-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="new-user-email">Email</Label>
              <Input id="new-user-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
            </div>
            <div className="grid gap-2">
              <Label>Role</Label>
              <Select value={toSelect(role)} onValueChange={(v) => setRole(fromSelect(v))}>
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="user">User</SelectItem>
                  <SelectItem value="admin">Admin</SelectItem>
                  <SelectItem value={PENDING}>Waiting for approval</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {create.isError && <p className="text-destructive text-sm">{create.error.message}</p>}
          </form>
          <DialogFooter>
            <Button
              type="submit"
              form="new-user"
              disabled={create.isPending || name.trim() === "" || !email.includes("@")}
            >
              <UserPlusIcon />
              Create user
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function NewTechnical({ onOpen }: { onOpen: (id: string) => void }) {
  const create = useCreateUser()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [role, setRole] = useState<Role>("user")
  const [devices, setDevices] = useState("")

  const start = () => {
    create.reset()
    setName("")
    setRole("user")
    setDevices("")
    setOpen(true)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const limits: Overrides = devices.trim() ? { maxSessions: Math.round(Number(devices)) } : {}
    create.mutate(
      { kind: "technical", name, role, limits },
      {
        onSuccess: (made) => {
          setOpen(false)
          onOpen(made.id)
        },
      },
    )
  }

  return (
    <>
      <Button size="sm" variant="outline" onClick={start}>
        <BotIcon />
        Technical account
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="grid-cols-[minmax(0,1fr)]">
          <DialogHeader>
            <DialogTitle>New technical account</DialogTitle>
            <DialogDescription>
              For CI suites and WebDriver runs. It has no email and never signs in; it works only through access tokens
              you issue on its page next.
            </DialogDescription>
          </DialogHeader>
          <form id="new-technical" onSubmit={submit} className="grid gap-4">
            <div className="grid gap-2">
              <Label htmlFor="new-technical-name">Name</Label>
              <Input
                id="new-technical-name"
                placeholder="e.g. GitLab CI, nightly regression"
                value={name}
                onChange={(e) => setName(e.target.value)}
                maxLength={100}
                autoFocus
              />
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="grid gap-2">
                <Label>Role</Label>
                <Select value={role} onValueChange={(v) => setRole(v as Role)}>
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="user">User</SelectItem>
                    <SelectItem value="admin">Admin</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="new-technical-devices">Devices at once</Label>
                <Input
                  id="new-technical-devices"
                  type="number"
                  min={0}
                  placeholder="role default"
                  value={devices}
                  onChange={(e) => setDevices(e.target.value)}
                />
              </div>
            </div>
            {create.isError && <p className="text-destructive text-sm">{create.error.message}</p>}
          </form>
          <DialogFooter>
            <Button type="submit" form="new-technical" disabled={create.isPending || name.trim() === ""}>
              <BotIcon />
              Create account
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
