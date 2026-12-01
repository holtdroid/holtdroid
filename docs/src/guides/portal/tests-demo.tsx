import {
  CheckCircle2Icon,
  ChevronDownIcon,
  ChevronRightIcon,
  FileCode2Icon,
  FilmIcon,
  GlobeIcon,
  Loader2Icon,
  ShoppingBagIcon,
  SmartphoneIcon,
} from "lucide-react"
import { cn } from "@/lib/utils"
import type { PortalState } from "../types"
import { Phone } from "./phone"

export function TestsDemo({ s }: { s: PortalState }) {
  const step = s.testsStep ?? 0
  const passed = step >= 2

  return (
    <div className="bg-stage relative flex size-full items-stretch gap-5 overflow-hidden p-5">
      {/* Left: Allure Report (#behaviors) UI */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-zinc-800 bg-[#0d1117] text-zinc-100 shadow-lg">
        {/* Allure top bar */}
        <div className="flex h-9 shrink-0 items-center justify-between border-b border-zinc-800/90 bg-[#151a23] px-3.5 text-xs">
          <div className="flex items-center gap-2">
            <span className="inline-flex size-4 items-center justify-center rounded bg-emerald-500/20 font-mono text-[10px] font-bold text-emerald-400">
              A
            </span>
            <span className="font-mono text-[11px] text-zinc-400">
              allure / #behaviors / <span className="text-zinc-200">CheckoutFlowTest</span>
            </span>
          </div>
          <span
            className={cn(
              "inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-mono text-[10px] font-semibold",
              passed
                ? "border border-emerald-500/40 bg-emerald-500/15 text-emerald-300"
                : "border border-sky-500/40 bg-sky-500/15 text-sky-300",
            )}
          >
            {passed ? <CheckCircle2Icon className="size-3" /> : <Loader2Icon className="size-3 animate-spin" />}
            {passed ? "PASSED · 3.1s" : step === 0 ? "RUNNING · 1.1s" : "RUNNING · 2.2s"}
          </span>
        </div>

        {/* Allure colored result bar */}
        <div className="flex h-1 w-full bg-zinc-800">
          <div
            className={cn("h-full transition-all duration-500", passed ? "w-full bg-emerald-500" : "bg-sky-500")}
            style={{ width: step === 0 ? "34%" : step === 1 ? "72%" : "100%" }}
          />
        </div>

        <div className="flex flex-1 flex-col gap-3 overflow-hidden p-4 text-[12px]">
          <div>
            <div className="flex flex-wrap items-center gap-1.5 font-mono text-[10.5px] text-zinc-400">
              <span className="rounded bg-zinc-800/90 px-1.5 py-0.5 text-zinc-300">Appium</span>
              <span className="rounded bg-zinc-800/90 px-1.5 py-0.5 text-zinc-300">holtdroid:options</span>
              <span className="rounded bg-zinc-800/90 px-1.5 py-0.5 text-zinc-300">native + webview</span>
            </div>
            <h3 className="mt-2 text-sm font-semibold text-zinc-100">should sign in and add item to cart</h3>
          </div>

          {/* Allure Execution Steps */}
          <div className="flex flex-1 flex-col gap-1.5 font-mono text-[11.5px]">
            <div className="text-[10px] font-semibold tracking-wider text-zinc-400 uppercase">Execution</div>

            {/* Step 1: Session launched */}
            <div className="rounded-lg border border-zinc-800/90 bg-zinc-900/50 px-3 py-2">
              <div className="flex items-center gap-2">
                <ChevronRightIcon className="size-3.5 text-zinc-500" />
                <CheckCircle2Icon className="size-3.5 shrink-0 text-emerald-400" />
                <span className="flex-1 truncate text-zinc-200">
                  Launch session <span className="text-zinc-400">(/wd/hub · emulator/7f3a9c)</span>
                </span>
                <span className="text-[10.5px] text-zinc-500 tabular-nums">780ms</span>
              </div>
            </div>

            {/* Step 2: Sign in */}
            <div className="rounded-lg border border-zinc-800/90 bg-zinc-900/50 px-3 py-2">
              <div className="flex items-center gap-2">
                <ChevronDownIcon className="size-3.5 text-zinc-400" />
                {step >= 1 ? (
                  <CheckCircle2Icon className="size-3.5 shrink-0 text-emerald-400" />
                ) : (
                  <Loader2Icon className="size-3.5 shrink-0 animate-spin text-sky-400" />
                )}
                <span className="flex-1 truncate font-medium text-zinc-100">Sign in to Pinecone account</span>
                <span className="text-[10.5px] text-zinc-500 tabular-nums">{step >= 1 ? "1.1s" : "…"}</span>
              </div>
              <div className="mt-1.5 grid gap-1 border-l border-zinc-800 pl-5 text-[11px] text-zinc-400">
                <div className="flex items-center justify-between gap-2">
                  <span>
                    <span className="text-emerald-400">✓</span> $(id=&quot;sign_in&quot;).click()
                  </span>
                  <span className="text-zinc-500 tabular-nums">240ms</span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span>
                    <span className={step >= 1 ? "text-emerald-400" : "text-sky-400"}>{step >= 1 ? "✓" : "⋯"}</span>{" "}
                    waitUntil text == &quot;Hi, Alex&quot;
                  </span>
                  <span className="text-zinc-500 tabular-nums">{step >= 1 ? "860ms" : "waiting"}</span>
                </div>
              </div>
            </div>

            {/* Step 3: Search & add to cart */}
            {step >= 1 && (
              <div className="rounded-lg border border-zinc-800/90 bg-zinc-900/50 px-3 py-2">
                <div className="flex items-center gap-2">
                  <ChevronDownIcon className="size-3.5 text-zinc-400" />
                  {step >= 2 ? (
                    <CheckCircle2Icon className="size-3.5 shrink-0 text-emerald-400" />
                  ) : (
                    <Loader2Icon className="size-3.5 shrink-0 animate-spin text-sky-400" />
                  )}
                  <span className="flex-1 truncate font-medium text-zinc-100">
                    Search &amp; add &quot;Cedar cone&quot; to cart
                  </span>
                  <span className="text-[10.5px] text-zinc-500 tabular-nums">{step >= 2 ? "1.2s" : "…"}</span>
                </div>
                <div className="mt-1.5 grid gap-1 border-l border-zinc-800 pl-5 text-[11px] text-zinc-400">
                  <div className="flex items-center justify-between gap-2">
                    <span>
                      <span className={step >= 2 ? "text-emerald-400" : "text-sky-400"}>{step >= 2 ? "✓" : "⋯"}</span>{" "}
                      type &quot;Cedar cone&quot; → context WEBVIEW
                    </span>
                    <span className="text-zinc-500 tabular-nums">{step >= 2 ? "410ms" : "running"}</span>
                  </div>
                  {step >= 2 && (
                    <div className="flex items-center justify-between gap-2">
                      <span>
                        <span className="text-emerald-400">✓</span> tap &quot;Buy&quot; → assert cart == 1
                      </span>
                      <span className="text-zinc-500 tabular-nums">790ms</span>
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>

          {/* Allure Attachments */}
          {step >= 2 && (
            <div className="flex flex-wrap items-center gap-2 border-t border-zinc-800/80 pt-2.5 font-mono text-[10.5px] text-zinc-300">
              <span className="text-zinc-500">Attachments:</span>
              <span className="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5">
                <FilmIcon className="size-3 text-teal-400" />
                recording.mp4
              </span>
              <span className="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5">
                <GlobeIcon className="size-3 text-sky-400" />
                mitm.har
              </span>
              <span className="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5">
                <FileCode2Icon className="size-3 text-amber-400" />
                logcat.txt
              </span>
            </div>
          )}
        </div>
      </div>

      {/* Right: Device executing WebDriver steps */}
      <div className="bg-background relative flex w-[348px] shrink-0 flex-col overflow-hidden rounded-xl border shadow-lg">
        <div className="bg-muted/70 flex h-9 shrink-0 items-center justify-between border-b px-3">
          <span className="flex items-center gap-1.5 font-mono text-[10.5px] text-muted-foreground">
            <SmartphoneIcon className="size-3" />
            /wd/hub · Pixel 8
          </span>
          <span
            className={cn(
              "inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-mono text-[10px] font-medium",
              passed
                ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
                : "bg-sky-500/15 text-sky-600 dark:text-sky-400",
            )}
          >
            {passed ? "Assertion OK" : "Executing"}
          </span>
        </div>

        <div className="relative grid flex-1 place-items-center overflow-hidden p-3">
          <Phone s={s} scale={0.77} />
          {step === 0 && (
            <div className="pointer-events-none absolute top-[57%] left-1/2 flex -translate-x-1/2 items-center gap-1 rounded-full border border-sky-400 bg-sky-500/20 px-2.5 py-0.5 font-mono text-[10px] font-medium text-sky-200 backdrop-blur-xs">
              click(#sign_in)
            </div>
          )}
          {step >= 2 && (
            <div className="bg-card/95 border-emerald-500/40 text-emerald-700 dark:text-emerald-300 shadow-float pointer-events-none absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-1.5 rounded-full border px-3 py-1 text-[11px] font-medium whitespace-nowrap backdrop-blur-sm">
              <ShoppingBagIcon className="size-3" />
              <span>Added &quot;Cedar cone&quot; · Cart: 1</span>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
