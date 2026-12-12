"use client"

import {
  useAttachFileMutation,
  useDetachFileMutation,
  useListAttachmentsQuery,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { Download01Icon, TrashIcon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { Separator } from "@workspace/ui/components/separator"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { useToast } from "@workspace/ui/components/toaster"
import { formatDateTime, formatFileSize, truncate } from "@workspace/ui/lib/format"

import { FileUpload } from "./FileUpload"

/** Attach files to any business entity. Uploads are linked after confirmation. */
export function AttachmentManager({
  entityType,
  entityId,
  label = "Attachments",
}: {
  entityType: string
  entityId: string | number
  label?: string
}) {
  const toast = useToast()
  const id = String(entityId)
  const [attach, { isLoading: attaching }] = useAttachFileMutation()
  const [detach, { isLoading: detaching }] = useDetachFileMutation()
  const { data, isLoading } = useListAttachmentsQuery(
    { entityType, entityId: id },
    { skip: !id },
  )

  const items = data?.data ?? []

  return (
    <section className="space-y-4">
      <div className="space-y-1">
        <h2 className="text-base font-semibold">{label}</h2>
        <p className="text-sm text-muted-foreground">
          Upload and link files to this record.
        </p>
      </div>

      <FileUpload
        folder={entityType}
        onUploaded={(fileId) => {
          attach({ entityType, entityId: id, fileId, kind: undefined })
            .unwrap()
            .then(() => toast.success("File attached"))
            .catch(() => toast.error("Could not attach file"))
        }}
      />

      <Separator />

      <div className="space-y-2">
        {isLoading ? (
          <p className="text-sm text-muted-foreground">Loading…</p>
        ) : items.length === 0 ? (
          <p className="text-sm text-muted-foreground">No attachments yet.</p>
        ) : (
          items.map((item) => (
            <div
              key={item.id}
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border px-3 py-2"
            >
              <div className="min-w-0 text-sm">
                <p className="truncate font-medium">
                  {truncate(
                    item.file?.originalName ?? item.fileId,
                    48,
                  )}
                </p>
                <p className="text-xs text-muted-foreground">
                  {formatFileSize(item.file?.size)} · {formatDateTime(item.createdAt)}
                </p>
              </div>
              <div className="flex items-center gap-2">
                {item.file?.checksumVerified ? (
                  <StatusBadge label="Verified" tone="success" />
                ) : null}
                <a
                  href={`/api/files/${item.fileId}/download`}
                  className="inline-flex items-center gap-1 text-sm underline-offset-4 hover:underline"
                >
                  <HugeiconsIcon icon={Download01Icon} strokeWidth={2} className="size-4" />
                  Download
                </a>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  title="Detach file"
                  aria-label="Detach file"
                  disabled={detaching || attaching}
                  onClick={() =>
                    detach(item.id)
                      .unwrap()
                      .then(() => toast.success("Attachment removed"))
                      .catch(() => toast.error("Could not remove attachment"))
                  }
                >
                  <HugeiconsIcon icon={TrashIcon} strokeWidth={2} className="size-4" />
                </Button>
              </div>
            </div>
          ))
        )}
      </div>
    </section>
  )
}
