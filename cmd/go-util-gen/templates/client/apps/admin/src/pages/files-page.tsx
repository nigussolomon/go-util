"use client"

import { useState } from "react"

import {
  useDeleteFileMutation,
  useGetFilesQuery,
  useLazyVerifyFileQuery,
  useLazyGetDownloadUrlQuery,
  type StoredFile,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { Download01Icon, Shield01Icon, TrashIcon } from "@hugeicons/core-free-icons"
import { Can } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { useToast } from "@workspace/ui/components/toaster"
import {
  formatDateTime,
  formatEmpty,
  formatFileSize,
  truncate,
} from "@workspace/ui/lib/format"

import { clientConfig } from "@/config/client-config"

export function FilesPage() {
  const toast = useToast()
  const [page, setPage] = useState(1)
  const [limit, setLimit] = useState(clientConfig.table.defaultPageSize)
  const [pendingDelete, setPendingDelete] = useState<StoredFile | null>(null)
  const [search, setSearch] = useState("")
  const [status, setStatus] = useState("all")
  const [kind, setKind] = useState("all")

  const { data, isLoading } = useGetFilesQuery({ page, limit })
  const [getDownloadUrl, { isFetching: downloading }] = useLazyGetDownloadUrlQuery()
  const [deleteFile, { isLoading: deleting }] = useDeleteFileMutation()
  const [verifyFile, { isFetching: verifying }] = useLazyVerifyFileQuery()
  const [verified, setVerified] = useState<Record<string, boolean>>({})

  const allRows = data?.data ?? []
  const meta = data?.meta ?? {}
  const statuses = [...new Set(allRows.map((file) => file.status ?? "unknown"))].sort()
  const rows = allRows.filter((file) => {
    if (status !== "all" && (file.status ?? "unknown") !== status) return false
    const mime = file.mimeType ?? ""
    if (kind === "pdf" && !mime.includes("pdf")) return false
    if (kind === "image" && !mime.startsWith("image/")) return false
    if (kind === "other" && (mime.includes("pdf") || mime.startsWith("image/"))) return false
    return true
  })

  async function download(file: StoredFile) {
    try {
      const result = await getDownloadUrl(file.id).unwrap()
      if (result.data?.downloadUrl) {
        window.open(result.data.downloadUrl, "_blank", "noopener,noreferrer")
      } else {
        toast.error("Download unavailable")
      }
    } catch {
      toast.error("Could not create a download link")
    }
  }

  async function confirmDelete() {
    if (!pendingDelete) return
    try {
      await deleteFile(pendingDelete.id).unwrap()
      toast.success("File deleted")
      setPendingDelete(null)
    } catch {
      toast.error("Could not delete file")
    }
  }

  const columns: DataTableColumn<StoredFile>[] = [
    {
      key: "name",
      header: "Name",
      value: (row) => row.originalName ?? row.key ?? row.id,
      render: (row) => (
        <span title={row.originalName ?? row.key}>
          {truncate(formatEmpty(row.originalName ?? row.key, "Unnamed file"), 42)}
        </span>
      ),
    },
    {
      key: "size",
      header: "Size",
      value: (row) => row.size ?? 0,
      render: (row) => formatFileSize(row.size),
    },
    {
      key: "mimeType",
      header: "Type",
      value: (row) => row.mimeType ?? "",
      render: (row) => formatEmpty(row.mimeType),
    },
    {
      key: "status",
      header: "Status",
      value: (row) => row.status ?? "",
      render: (row) => (
        <StatusBadge
          label={row.status ?? "unknown"}
          tone={row.status === "confirmed" ? "success" : "neutral"}
        />
      ),
    },
    {
      key: "createdAt",
      header: "Uploaded",
      value: (row) => row.createdAt ?? "",
      render: (row) => formatDateTime(row.createdAt),
    },
    {
      key: "integrity",
      header: "Integrity",
      value: (row) => row.checksum ?? "",
      render: (row) => {
        const result = verified[row.id]
        if (!row.checksum) return "No checksum"
        return result === undefined
          ? row.checksumVerified
            ? "Verified on upload"
            : "Not verified"
          : result
            ? "Verified"
            : "Tampered"
      },
    },
    {
      key: "actions",
      header: "",
      render: (row) => (
        <div className="flex items-center justify-end gap-1">
          <Button
            variant="ghost"
            size="icon-sm"
            title="Download"
            aria-label="Download file"
            disabled={downloading}
            onClick={() => download(row)}
          >
            <HugeiconsIcon icon={Download01Icon} strokeWidth={2} className="size-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            title="Verify checksum"
            aria-label="Verify file integrity"
            disabled={verifying || !row.checksum}
            onClick={async () => {
              try {
                const result = await verifyFile(row.id).unwrap()
                const valid = result.data?.valid ?? false
                setVerified((current) => ({ ...current, [row.id]: valid }))
                toast[valid ? "success" : "error"](
                  valid ? "Checksum matches" : "File appears tampered",
                )
              } catch {
                toast.error("Could not verify file")
              }
            }}
          >
            <HugeiconsIcon icon={Shield01Icon} strokeWidth={2} className="size-4" />
          </Button>
          <Can permission="files.delete" mutation>
            <Button
              variant="ghost"
              size="icon-sm"
              title="Delete"
              aria-label="Delete file"
              onClick={() => setPendingDelete(row)}
            >
              <HugeiconsIcon icon={TrashIcon} strokeWidth={2} className="size-4" />
            </Button>
          </Can>
        </div>
      ),
    },
  ]

  return (
    <div className="w-full space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Files</h2>
        <p className="text-sm text-muted-foreground">
          Browse, download and manage workspace files.
        </p>
      </div>

      {isLoading ? (
        <Skeleton className="h-64 w-full" />
      ) : (
        <DataTable
          data={rows}
          config={{
            columns,
            getRowId: (row) => row.id,
            searchable: true,
            search,
            onSearchChange: setSearch,
            searchPlaceholder: "Search files…",
            filters: (
              <div className="flex w-full flex-wrap items-end gap-2 md:w-auto">
                <ContainedSelect
                  className="w-full md:w-44"
                  label="Status"
                  value={status}
                  onValueChange={setStatus}
                  options={[
                    { value: "all", label: "All statuses" },
                    ...statuses.map((value) => ({ value, label: value })),
                  ]}
                />
                <ContainedSelect
                  className="w-full md:w-44"
                  label="Type"
                  value={kind}
                  onValueChange={setKind}
                  options={[
                    { value: "all", label: "All types" },
                    { value: "pdf", label: "PDF" },
                    { value: "image", label: "Images" },
                    { value: "other", label: "Other" },
                  ]}
                />
              </div>
            ),
            pageSize: limit,
            pageSizeOptions: clientConfig.table.pageSizeOptions,
            pagination: {
              page,
              pageSize: limit,
              total: Number(meta.total ?? rows.length),
              pageCount: Math.max(1, Number(meta.totalPages ?? 1)),
              onPageChange: setPage,
              onPageSizeChange: (size) => {
                setLimit(size)
                setPage(1)
              },
            },
            emptyMessage: clientConfig.table.emptyMessage,
          }}
        />
      )}

      <Dialog open={pendingDelete !== null} onOpenChange={(open) => !open && setPendingDelete(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete file</DialogTitle>
            <DialogDescription>
              {pendingDelete?.originalName ?? pendingDelete?.key ?? "This file"} will be
              removed. This cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setPendingDelete(null)}>
              Cancel
            </Button>
            <Button variant="destructive" onClick={confirmDelete} disabled={deleting}>
              {deleting ? "Deleting…" : "Delete"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
