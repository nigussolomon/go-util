import * as React from "react"

import { createIdempotencyKey, putObject, useConfirmUploadMutation, useRequestUploadMutation } from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import {
  Cancel01Icon,
  CheckmarkBadgeIcon,
  CloudUploadIcon,
  Delete02Icon,
  Tick01Icon,
} from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { Progress } from "@workspace/ui/components/progress"
import { formatFileSize } from "@workspace/ui/lib/format"
import { cn } from "@workspace/ui/lib/utils"

type UploadItem = {
  id: string
  file: File
  progress: number
  status: "uploading" | "confirming" | "done" | "error"
  preview?: string
  error?: string
}


async function fileChecksum(file: File): Promise<string> {
  if (!globalThis.crypto?.subtle) return ""
  const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer())
  return [...new Uint8Array(digest)]
    .map((byte) => byte.toString(16).padStart(2, "0"))
    .join("")
}

export function FileUpload({
  accept,
  maxSizeMB = 10,
  multiple = true,
  folder = "uploads",
  onUploaded,
}: {
  accept?: string
  maxSizeMB?: number
  multiple?: boolean
  folder?: string
  onUploaded?: (fileId: string) => void
}) {
  const [items, setItems] = React.useState<UploadItem[]>([])
  const [dragging, setDragging] = React.useState(false)
  const inputRef = React.useRef<HTMLInputElement>(null)
  const previewUrlsRef = React.useRef<Set<string>>(new Set())
  const [requestUpload] = useRequestUploadMutation()
  const [confirmUpload] = useConfirmUploadMutation()

  React.useEffect(() => {
    const urls = previewUrlsRef.current
    return () => {
      for (const url of urls) {
        URL.revokeObjectURL(url)
      }
      urls.clear()
    }
  }, [])

  const update = React.useCallback((id: string, patch: Partial<UploadItem>) => {
    setItems((current) =>
      current.map((item) => (item.id === id ? { ...item, ...patch } : item)),
    )
  }, [])

  const upload = React.useCallback(
    async (file: File) => {
      const id = crypto.randomUUID()
      const preview = file.type.startsWith("image/")
        ? URL.createObjectURL(file)
        : undefined
      if (preview) previewUrlsRef.current.add(preview)
      setItems((current) => [
        ...current,
        { id, file, progress: 0, status: "uploading", preview },
      ])

      try {
        const idempotencyKey = createIdempotencyKey()
        const ticket = (
          await requestUpload({
            fileName: file.name,
            mimeType: file.type || "application/octet-stream",
            folder,
            checksum: await fileChecksum(file),
            idempotencyKey,
          }).unwrap()
        ).data
        if (!ticket) throw new Error("No upload ticket returned")

        await putObject({
          url: ticket.uploadUrl,
          file,
          contentType: file.type || "application/octet-stream",
          headers: ticket.headers,
          onProgress: (progress) => update(id, { progress }),
        })
        update(id, { status: "confirming", progress: 100 })
        await confirmUpload({ fileId: ticket.fileId, key: ticket.key, idempotencyKey }).unwrap()
        update(id, { status: "done" })
        onUploaded?.(ticket.fileId)
      } catch (error) {
        update(id, {
          status: "error",
          error: error instanceof Error ? error.message : "Upload failed",
        })
      }
    },
    [requestUpload, confirmUpload, folder, onUploaded, update],
  )

  const onFiles = React.useCallback(
    (files: FileList | null) => {
      if (!files) return
      for (const file of Array.from(files)) {
        if (file.size > maxSizeMB * 1024 * 1024) {
          const id = crypto.randomUUID()
          setItems((current) => [
            ...current,
            {
              id,
              file,
              progress: 0,
              status: "error",
              error: `Max size is ${maxSizeMB} MB`,
            },
          ])
          continue
        }
        void upload(file)
      }
    },
    [maxSizeMB, upload],
  )

  return (
    <div className="w-full space-y-4">
      <div
        onDragOver={(event) => {
          event.preventDefault()
          setDragging(true)
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(event) => {
          event.preventDefault()
          setDragging(false)
          onFiles(event.dataTransfer.files)
        }}
        onClick={() => inputRef.current?.click()}
        className={cn(
          "flex cursor-pointer flex-col items-center justify-center gap-2 rounded-xl border border-dashed p-10 text-center transition-colors",
          dragging
            ? "border-primary bg-primary/5"
            : "border-border hover:bg-muted/50",
        )}
      >
        <HugeiconsIcon icon={CloudUploadIcon} strokeWidth={1.5} className="size-8 text-muted-foreground" />
        <p className="text-sm font-medium">Drop files here or click to browse</p>
        <p className="text-xs text-muted-foreground">
          Images and PDFs up to {maxSizeMB} MB
        </p>
        <input
          ref={inputRef}
          type="file"
          className="hidden"
          accept={accept}
          multiple={multiple}
          onChange={(event) => {
            onFiles(event.target.files)
            event.target.value = ""
          }}
        />
      </div>

      {items.length > 0 ? (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {items.map((item) => (
            <div key={item.id} className="flex gap-3 rounded-xl border p-3">
              <div className="flex size-16 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted">
                {item.preview ? (
                  <img
                    src={item.preview}
                    alt={item.file.name}
                    className="size-full object-cover"
                  />
                ) : (
                  <span className="text-xs font-medium uppercase text-muted-foreground">
                    {item.file.name.split(".").pop()?.slice(0, 4) ?? "file"}
                  </span>
                )}
              </div>
              <div className="min-w-0 flex-1 space-y-2">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">{item.file.name}</p>
                    <p className="text-xs text-muted-foreground">
                      {formatFileSize(item.file.size)}
                    </p>
                  </div>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-7 shrink-0"
                    onClick={() =>
                      setItems((current) => {
                        const target = current.find((i) => i.id === item.id)
                        if (target?.preview) {
                          URL.revokeObjectURL(target.preview)
                          previewUrlsRef.current.delete(target.preview)
                        }
                        return current.filter((i) => i.id !== item.id)
                      })
                    }
                    aria-label="Remove"
                  >
                    <HugeiconsIcon icon={Delete02Icon} strokeWidth={2} className="size-4" />
                  </Button>
                </div>
                {item.status === "error" ? (
                  <p className="flex items-center gap-1 text-xs text-destructive">
                    <HugeiconsIcon icon={Cancel01Icon} className="size-3.5" />
                    {item.error}
                  </p>
                ) : item.status === "done" ? (
                  <p className="flex items-center gap-1 text-xs text-emerald-600">
                    <HugeiconsIcon icon={CheckmarkBadgeIcon} className="size-3.5" />
                    Uploaded
                  </p>
                ) : (
                  <div className="space-y-1">
                    <Progress value={item.progress} className="h-1.5" />
                    <p className="flex items-center gap-1 text-xs text-muted-foreground">
                      <HugeiconsIcon icon={Tick01Icon} className="size-3.5" />
                      {item.status === "confirming" ? "Finalizing…" : `${item.progress}%`}
                    </p>
                  </div>
                )}
              </div>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}
