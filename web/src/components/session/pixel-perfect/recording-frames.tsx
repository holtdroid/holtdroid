import { useQuery } from "@tanstack/react-query"
import {
  ArrowLeftIcon,
  DownloadIcon,
  EyeIcon,
  EyeOffIcon,
  FrameIcon,
  Loader2Icon,
  ScanSearchIcon,
  Trash2Icon,
} from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import type { PixelFrame } from "@/api/client"
import { useDeletePixelFrame } from "@/api/queries"
import { IconButton } from "@/components/session/icon-button"
import { fileName, MarksList, ViewControls } from "@/components/session/pixel-perfect/panel"
import { Viewer } from "@/components/session/pixel-perfect/viewer"
import { Button } from "@/components/ui/button"
import { download } from "@/lib/adb"
import { type Blend, invert } from "@/lib/pixel-perfect/frame"
import { renderSheet } from "@/lib/pixel-perfect/sheet"
import type { RecordingFiles } from "@/lib/recording/files"
import { clock } from "@/lib/recording/timeline"
import { cn } from "@/lib/utils"

export type FramesTarget = { label?: string; versionName?: string; device?: string; density?: number | null }

function pictureNames(f: PixelFrame) {
  return { screen: `pixel-${f.id}-screen.png`, reference: `pixel-${f.id}-reference.png` }
}

async function picture(files: RecordingFiles, name: string) {
  return new Blob([await files.bytes(name)], { type: "image/png" })
}

async function loadFrame(files: RecordingFiles, f: PixelFrame) {
  const names = pictureNames(f)
  const [screenBlob, referenceBlob] = await Promise.all([picture(files, names.screen), picture(files, names.reference)])
  const [screen, ref] = await Promise.all([createImageBitmap(screenBlob), createImageBitmap(referenceBlob)])
  const reference = new OffscreenCanvas(ref.width, ref.height)
  reference.getContext("2d")?.drawImage(ref, 0, 0)
  ref.close()
  return { screen, reference }
}

/** The Pixel perfect comparisons saved into a recording: a stack of cards, and one opened to look at. */
export function RecordingFrames({
  frames,
  files,
  recording,
  target,
  onSeek,
}: {
  frames: PixelFrame[]
  files: RecordingFiles
  /** The recording's id when the viewer owns it and may delete frames. */
  recording?: string
  target: FramesTarget
  onSeek: (t: number) => void
}) {
  const [open, setOpen] = useState<string | null>(null)
  const frame = frames.find((f) => f.id === open)

  if (frames.length === 0) {
    return (
      <div className="text-muted-foreground grid flex-1 place-items-center p-8 text-center">
        <div className="grid justify-items-center gap-3">
          <div className="bg-muted grid size-14 place-items-center rounded-2xl">
            <FrameIcon className="size-7 opacity-70" />
          </div>
          <p className="text-foreground font-medium">No Pixel perfect frames</p>
          <p className="max-w-xs text-sm">
            Compare the screen with a design on a session&apos;s Pixel perfect tab while it records, and press{" "}
            <strong>Save to recording</strong> to keep it here.
          </p>
        </div>
      </div>
    )
  }

  if (frame) {
    return (
      <FrameView
        key={frame.id}
        frame={frame}
        files={files}
        recording={recording}
        target={target}
        onBack={() => setOpen(null)}
        onSeek={onSeek}
      />
    )
  }

  return (
    <div className="grid content-start gap-6 overflow-y-auto p-4 [grid-template-columns:repeat(auto-fill,minmax(9.5rem,1fr))]">
      {frames.map((f) => (
        <button
          key={f.id}
          type="button"
          className="group grid cursor-pointer gap-2 text-left"
          onClick={() => {
            setOpen(f.id)
            onSeek(f.t)
          }}
        >
          <span className="relative block">
            <span className="bg-muted absolute inset-0 translate-x-2 translate-y-2 rotate-3 rounded-xl border" />
            <span className="bg-muted/80 absolute inset-0 translate-x-1 translate-y-1 rotate-1 rounded-xl border" />
            <Card frame={f} files={files} />
          </span>
          <span className="grid min-w-0 gap-0.5">
            <span className="truncate text-sm font-medium" title={f.name}>
              {f.name}
            </span>
            <span className="text-muted-foreground font-mono text-xs tabular-nums">
              {clock(f.t)}
              {f.marks.length > 0 && ` · ${f.marks.length} ${f.marks.length === 1 ? "mark" : "marks"}`}
            </span>
          </span>
        </button>
      ))}
    </div>
  )
}

function Card({ frame: f, files }: { frame: PixelFrame; files: RecordingFiles }) {
  const url = useQuery({
    queryKey: ["pixel-frame-card", f.id, f.screenUrl ?? ""],
    queryFn: async () => URL.createObjectURL(await picture(files, pictureNames(f).screen)),
    staleTime: Infinity,
    gcTime: Infinity,
  })
  return (
    <span
      className="bg-card relative block overflow-hidden rounded-xl border shadow-sm transition-transform group-hover:-translate-y-0.5"
      style={{ aspectRatio: `${f.width} / ${f.height}` }}
    >
      {url.data ? (
        <img src={url.data} alt="" className="size-full object-cover" />
      ) : (
        <Loader2Icon className="text-muted-foreground absolute inset-0 m-auto size-4 animate-spin" />
      )}
      {f.marks.length > 0 && (
        <span className="absolute top-1.5 right-1.5 rounded-md bg-amber-500 px-1.5 text-[11px] font-semibold text-black">
          {f.marks.length}
        </span>
      )}
    </span>
  )
}

function FrameView({
  frame: f,
  files,
  recording,
  target,
  onBack,
  onSeek,
}: {
  frame: PixelFrame
  files: RecordingFiles
  recording?: string
  target: FramesTarget
  onBack: () => void
  onSeek: (t: number) => void
}) {
  const [opacity, setOpacity] = useState(f.opacity)
  const [blend, setBlend] = useState<Blend>(f.blend)
  const [showPadding, setShowPadding] = useState(true)
  const [loupe, setLoupe] = useState(true)
  const [selected, setSelected] = useState<number | null>(null)
  const [exporting, setExporting] = useState(false)
  const remove = useDeletePixelFrame(recording ?? "")
  const pictures = useQuery({
    queryKey: ["pixel-frame", f.id, f.screenUrl ?? ""],
    queryFn: () => loadFrame(files, f),
    staleTime: Infinity,
  })
  const inverted = useQuery({
    queryKey: ["pixel-frame-inverted", f.id, f.screenUrl ?? ""],
    queryFn: () => invert(pictures.data!.reference),
    enabled: blend === "invert" && !!pictures.data,
    staleTime: Infinity,
  })
  const size = { w: f.width, h: f.height }

  const exportSheet = async () => {
    if (!pictures.data) return
    setExporting(true)
    try {
      const blob = await renderSheet({
        screen: pictures.data.screen,
        reference: pictures.data.reference,
        size,
        padding: f.padding,
        image: f.image,
        color: f.color,
        marks: f.marks,
        title: f.name,
        subtitle: [target.label, target.versionName, target.device, `recording at ${clock(f.t)}`]
          .filter(Boolean)
          .join(" · "),
      })
      download(blob, fileName(f.name))
    } catch (e) {
      toast.error("Could not make the picture", { description: e instanceof Error ? e.message : String(e) })
    } finally {
      setExporting(false)
    }
  }

  return (
    <div className="@container flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b p-2">
        <IconButton label="All frames" onClick={onBack}>
          <ArrowLeftIcon />
        </IconButton>
        <span className="min-w-0 truncate text-sm font-medium" title={f.name}>
          {f.name}
        </span>
        <Button size="sm" variant="ghost" className="font-mono tabular-nums" onClick={() => onSeek(f.t)}>
          {clock(f.t)}
        </Button>
        <ViewControls
          opacity={opacity}
          blend={blend}
          onChange={(p) => {
            if (p.opacity !== undefined) setOpacity(p.opacity)
            if (p.blend) setBlend(p.blend)
          }}
        />
        <IconButton
          label={showPadding ? "Hide the padding" : "Show the padding"}
          onClick={() => setShowPadding(!showPadding)}
        >
          {showPadding ? <EyeIcon /> : <EyeOffIcon />}
        </IconButton>
        <IconButton
          label={loupe ? "Hide the loupe" : "Show a loupe over the pointer"}
          aria-pressed={loupe}
          onClick={() => setLoupe(!loupe)}
          className={cn(loupe && "bg-muted")}
        >
          <ScanSearchIcon />
        </IconButton>
        <div className="ml-auto flex items-center gap-1">
          {recording && (
            <IconButton
              label="Delete the frame"
              disabled={remove.isPending}
              onClick={() => {
                if (!window.confirm(`Delete the frame “${f.name}” at ${clock(f.t)}?`)) return
                remove.mutate(f.id, {
                  onSuccess: onBack,
                  onError: (e) => toast.error("Could not delete", { description: e.message }),
                })
              }}
            >
              <Trash2Icon />
            </IconButton>
          )}
          <Button size="sm" disabled={!pictures.data || exporting} onClick={() => void exportSheet()}>
            {exporting ? <Loader2Icon className="animate-spin" /> : <DownloadIcon />}
            Save as image
          </Button>
        </div>
      </div>
      <div className="flex min-h-0 flex-1 flex-col @2xl:flex-row">
        {pictures.data ? (
          <Viewer
            className="min-h-80 flex-1 p-3"
            screen={pictures.data.screen}
            size={size}
            reference={pictures.data.reference}
            inverted={inverted.data ?? null}
            opacity={opacity}
            blend={blend === "invert" && !inverted.data ? "normal" : blend}
            padding={f.padding}
            image={f.image ?? null}
            density={target.density ?? null}
            color={f.color}
            showPadding={showPadding}
            loupe={loupe}
            marks={f.marks}
            selected={selected}
            onSelect={setSelected}
          />
        ) : (
          <div className="text-muted-foreground grid min-h-80 flex-1 place-items-center text-sm">
            {pictures.isError ? (
              `Could not load the frame: ${pictures.error.message}`
            ) : (
              <Loader2Icon className="animate-spin" />
            )}
          </div>
        )}
        {f.marks.length > 0 && (
          <aside className="overflow-y-auto border-t p-3 @2xl:w-64 @2xl:border-t-0 @2xl:border-l">
            <h3 className="mb-2 text-sm font-medium">Marked areas</h3>
            <MarksList marks={f.marks} selected={selected} onSelect={setSelected} />
          </aside>
        )}
      </div>
    </div>
  )
}
