import { CheckIcon, EyeIcon, LockIcon, Maximize2Icon, SparklesIcon, TerminalIcon, XIcon } from "lucide-react"
import type { PortalState } from "../types"
import { Phone } from "./phone"

export function McpDemo({ s }: { s: PortalState }) {
  const step = s.mcpStep ?? 0

  return (
    <div className="bg-stage relative flex size-full items-stretch gap-5 overflow-hidden p-5">
      {/* Left: Claude Code–style agent terminal/chat */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-zinc-800 bg-[#0d1017] text-zinc-100 shadow-lg">
        <div className="flex h-9 shrink-0 items-center justify-between border-b border-zinc-800/90 bg-[#131722] px-3.5 text-xs">
          <div className="flex items-center gap-2.5">
            <span className="flex gap-1.5">
              <span className="size-2.5 rounded-full bg-red-400/80" />
              <span className="size-2.5 rounded-full bg-amber-400/80" />
              <span className="size-2.5 rounded-full bg-emerald-400/80" />
            </span>
            <span className="flex items-center gap-1.5 font-mono text-[11px] text-zinc-300">
              <TerminalIcon className="size-3 text-teal-400" />
              Claude Code · ~/pinecone-tests
            </span>
          </div>
          <span className="inline-flex items-center gap-1.5 rounded-full border border-teal-500/30 bg-teal-500/10 px-2 py-0.5 font-mono text-[10px] text-teal-300">
            <SparklesIcon className="size-2.5" />
            MCP: holtdroid
          </span>
        </div>

        <div className="flex flex-1 flex-col gap-3.5 overflow-hidden p-4 font-mono text-[12px] leading-relaxed">
          {/* User prompt */}
          <div className="rounded-lg border border-zinc-800 bg-zinc-900/80 px-3.5 py-2.5 text-zinc-100">
            <span className="mr-2 font-semibold text-teal-400">&gt;</span>
            Check why checkout in Pinecone drops WebView cookies, trace the 401 and let me watch the phone live
          </div>

          {/* Step 0: session launch + watch window */}
          <div className="grid gap-1">
            <div className="flex items-center gap-2 text-zinc-200">
              <span className="size-1.5 rounded-full bg-teal-400" />
              <span className="font-semibold text-teal-300">holtdroid_act</span>
              <span className="text-zinc-400">
                (action=&quot;sessions.launch&quot;, build=&quot;pinecone-2.4&quot;, inspectHttps=true)
              </span>
            </div>
            <div className="border-l border-zinc-800 pl-3.5 text-[11px] text-zinc-400">
              <div>
                └ session=<span className="text-zinc-200">emulator/7f3a9c</span> state=
                <span className="text-emerald-400">ready</span> loc=<span className="text-zinc-200">nl</span>
              </div>
              <div>
                └ watchUrl=
                <span className="text-sky-300 underline decoration-sky-400/50">
                  https://holtdroid.example.com/watch/9e4a7c
                </span>
              </div>
            </div>
          </div>

          {/* Step 1: UI run + MITM inspect */}
          {step >= 1 ? (
            <div className="grid gap-2.5">
              <div className="grid gap-1">
                <div className="flex items-center gap-2 text-zinc-200">
                  <span className="size-1.5 rounded-full bg-teal-400" />
                  <span className="font-semibold text-teal-300">holtdroid_act</span>
                  <span className="text-zinc-400">
                    (action=&quot;ui.run&quot;, steps=[tap:&quot;Sign in&quot;, type:&quot;alex@...&quot;,
                    observe:&quot;diff&quot;])
                  </span>
                </div>
                <div className="border-l border-zinc-800 pl-3.5 text-[11px] text-zinc-400">
                  └ Native login ok → opened <span className="text-zinc-200">WEBVIEW_com.pinecone.shop</span>
                </div>
              </div>

              <div className="grid gap-1">
                <div className="flex items-center gap-2 text-zinc-200">
                  <span className="size-1.5 rounded-full bg-amber-400" />
                  <span className="font-semibold text-teal-300">holtdroid_inspect</span>
                  <span className="text-zinc-400">(action=&quot;mitm.flows&quot;, failedOnly=true)</span>
                </div>
                <div className="border-l border-zinc-800 pl-3.5 text-[11px] text-zinc-400">
                  └ <span className="text-rose-400">401 GET</span> /api/checkout/cart — Cookie header missing on
                  cross-site WebView redirect
                </div>
              </div>
            </div>
          ) : (
            <div className="flex items-center gap-2 text-[11px] text-zinc-400">
              <span className="size-1.5 animate-pulse rounded-full bg-teal-400" />
              Opened <span className="text-zinc-200">watchUrl</span> side-by-side; driving login with semantic ui.run…
            </div>
          )}

          {/* Step 2: fix + clear-webview */}
          {step >= 2 && (
            <div className="grid gap-2">
              <div className="grid gap-1">
                <div className="flex items-center gap-2 text-zinc-200">
                  <span className="size-1.5 rounded-full bg-emerald-400" />
                  <span className="font-semibold text-teal-300">holtdroid_act</span>
                  <span className="text-zinc-400">(action=&quot;app.control&quot;, op=&quot;clear-webview&quot;)</span>
                </div>
                <div className="border-l border-zinc-800 pl-3.5 text-[11px] text-zinc-400">
                  └ WebView cache cleared while native login stayed signed in
                </div>
              </div>
              <div className="mt-1 flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-[11.5px] text-emerald-200">
                <CheckIcon className="size-3.5 shrink-0 text-emerald-400" />
                <span>
                  Verified GET /api/checkout/cart → <strong className="text-emerald-300">200 OK</strong>. Appium test
                  selectors verified and saved.
                </span>
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Right: compact narrow /watch browser window */}
      <div className="bg-background relative flex w-[348px] shrink-0 flex-col overflow-hidden rounded-xl border shadow-lg">
        <div className="bg-muted/70 flex h-9 shrink-0 items-center gap-2 border-b px-3">
          <span className="flex gap-1.5">
            <span className="size-2.5 rounded-full bg-red-400/80" />
            <span className="size-2.5 rounded-full bg-amber-400/80" />
            <span className="size-2.5 rounded-full bg-emerald-400/80" />
          </span>
          <span className="bg-background text-muted-foreground flex h-5.5 min-w-0 flex-1 items-center gap-1.5 rounded px-2 font-mono text-[10.5px]">
            <LockIcon className="size-2.5 shrink-0" />
            <span className="truncate">/watch/9e4a7c</span>
          </span>
          <span className="text-muted-foreground flex items-center gap-1 font-mono text-[10px]">
            <EyeIcon className="size-2.5" />
            Live
          </span>
        </div>

        <div className="relative grid flex-1 place-items-center overflow-hidden p-3">
          <Phone s={s} scale={0.77} />
          <div className="bg-card/92 text-muted-foreground shadow-float pointer-events-none absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-1.5 rounded-full border px-2.5 py-1 text-[10.5px] whitespace-nowrap backdrop-blur-sm">
            <Maximize2Icon className="size-2.5 shrink-0" />
            <span>Widen window to see all tools</span>
            <XIcon className="size-2.5 opacity-60" />
          </div>
        </div>
      </div>
    </div>
  )
}
