import "./index.css"
import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from "@tanstack/react-router"
import { ThemeProvider } from "next-themes"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { ApiError } from "@/api/client"
import { useAuth } from "@/api/queries"
import { AppShell } from "@/components/app-shell"
import { AuthGate } from "@/components/auth-gate"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import { AccountPage } from "@/pages/account"
import { ScriptsPage, validateScriptsSearch } from "@/pages/scripts"
import { AppDataPage } from "@/pages/app-data"
import { PixelPerfectPage } from "@/pages/pixel-perfect"
import { AuditPage, validateAuditSearch } from "@/pages/audit"
import { ComputersPage } from "@/pages/computers"
import { HomePage } from "@/pages/home"
import { InventoryPage } from "@/pages/inventory"
import { InvitePage } from "@/pages/invite"
import { LaunchPage, validateLaunchSearch } from "@/pages/launch"
import { MCPPage } from "@/pages/mcp"
import { OpenRecordingPage } from "@/pages/open-recording"
import { RecordingPage } from "@/pages/recording"
import { RecordingsPage } from "@/pages/recordings"
import { SessionPage } from "@/pages/session"
import { UsagePage, validateUsageSearch } from "@/pages/usage"
import { UsersPage, validateUsersSearch } from "@/pages/users"

const onUnauthorized = (error: Error) => {
  if (error instanceof ApiError && error.status === 401) void queryClient.invalidateQueries({ queryKey: ["auth"] })
}

const queryClient: QueryClient = new QueryClient({
  queryCache: new QueryCache({ onError: onUnauthorized }),
  mutationCache: new MutationCache({ onError: onUnauthorized }),
  defaultOptions: {
    queries: {
      retry: (count, error) => !(error instanceof ApiError && error.status < 500) && count < 2,
      refetchOnWindowFocus: false,
    },
  },
})

const rootRoute = createRootRoute({ component: Outlet })

const portalRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: "_portal",
  component: () => (
    <AuthGate>
      <AppShell>
        <Outlet />
      </AppShell>
    </AuthGate>
  ),
})

const sharedRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/r/$token",
  component: function Shared() {
    const { token } = sharedRoute.useParams()
    const auth = useAuth()
    const page = <RecordingPage key={token} source={{ kind: "shared", token }} />
    if (auth.data?.identity && !auth.data.identity.pending) return <AppShell>{page}</AppShell>
    return <div className="h-dvh">{page}</div>
  },
})

const openRoute = createRoute({ getParentRoute: () => rootRoute, path: "/open", component: OpenRecordingPage })

const inviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/invite/$token",
  component: function Invite() {
    const { token } = inviteRoute.useParams()
    return <InvitePage key={token} token={token} />
  },
})

const watchRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/watch/$token",
  component: function Watch() {
    const { token } = watchRoute.useParams()
    const auth = useAuth()
    const page = <SessionPage key={`watch:${token}`} source={{ kind: "shared", token }} />
    if (auth.data?.identity && !auth.data.identity.pending) return <AppShell>{page}</AppShell>
    return <div className="h-dvh">{page}</div>
  },
})

const homeRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/",
  validateSearch: (
    search: Record<string, unknown>,
  ): { source?: string; launch?: string; quick?: boolean; upload?: boolean } => ({
    source: typeof search.source === "string" ? search.source : undefined,
    launch: typeof search.launch === "string" ? search.launch : undefined,
    quick: search.quick === 1 || search.quick === "1" || search.quick === true ? true : undefined,
    upload: search.upload === 1 || search.upload === "1" || search.upload === true ? true : undefined,
  }),
  component: HomePage,
})

const appRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/apps/$pkg",
  validateSearch: (search: Record<string, unknown>): { label?: string } => ({
    label: typeof search.label === "string" ? search.label : undefined,
  }),
  component: function App() {
    const { pkg } = appRoute.useParams()
    const { label } = appRoute.useSearch()
    return <HomePage key={`${pkg}\0${label ?? ""}`} pkg={pkg} label={label} />
  },
})

const sessionRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/session/$provider/$id",
  component: function Session() {
    const { provider, id } = sessionRoute.useParams()
    return <SessionPage key={`${provider}/${id}`} source={{ kind: "own", provider, id }} />
  },
})

const launchRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/launch",
  validateSearch: validateLaunchSearch,
  component: function Launch() {
    const search = launchRoute.useSearch()
    return <LaunchPage key={JSON.stringify(search)} {...search} />
  },
})

const computersRoute = createRoute({ getParentRoute: () => portalRoute, path: "/computers", component: ComputersPage })
const mcpRoute = createRoute({ getParentRoute: () => portalRoute, path: "/mcp", component: MCPPage })

const auditRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/audit",
  validateSearch: validateAuditSearch,
  component: AuditPage,
})

const usageRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/usage",
  validateSearch: validateUsageSearch,
  component: UsagePage,
})

const inventoryRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/inventory",
  component: function Inventory() {
    return <InventoryPage tab="devices" />
  },
})

const inventorySessionsRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/inventory/sessions",
  component: function InventorySessions() {
    return <InventoryPage tab="sessions" />
  },
})

const inventoryDevToolsRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/inventory/devtools",
  component: function InventoryDevTools() {
    return <InventoryPage tab="devtools" />
  },
})

const appDataRoute = createRoute({ getParentRoute: () => portalRoute, path: "/app-data", component: AppDataPage })

const pixelPerfectRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/pixel-perfect",
  component: PixelPerfectPage,
})

const scriptsRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/scripts",
  validateSearch: validateScriptsSearch,
  component: ScriptsPage,
})

const accountRoute = createRoute({ getParentRoute: () => portalRoute, path: "/account", component: AccountPage })

const usersRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/users",
  validateSearch: validateUsersSearch,
  component: UsersPage,
})

const recordingsRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/recordings",
  component: RecordingsPage,
})

const recordingRoute = createRoute({
  getParentRoute: () => portalRoute,
  path: "/recordings/$id",
  component: function Recording() {
    const { id } = recordingRoute.useParams()
    return <RecordingPage key={id} source={{ kind: "own", id }} />
  },
})

const router = createRouter({
  routeTree: rootRoute.addChildren([
    portalRoute.addChildren([
      homeRoute,
      appRoute,
      launchRoute,
      sessionRoute,
      computersRoute,
      mcpRoute,
      auditRoute,
      usageRoute,
      inventoryRoute,
      inventorySessionsRoute,
      inventoryDevToolsRoute,
      appDataRoute,
      pixelPerfectRoute,
      scriptsRoute,
      accountRoute,
      usersRoute,
      recordingsRoute,
      recordingRoute,
    ]),
    sharedRoute,
    openRoute,
    inviteRoute,
    watchRoute,
  ]),
})

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router
  }
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <RouterProvider router={router} />
          <Toaster richColors offset={{ bottom: 88 }} mobileOffset={{ bottom: 88 }} />
        </TooltipProvider>
      </QueryClientProvider>
    </ThemeProvider>
  </StrictMode>,
)
