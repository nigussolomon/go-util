import { useState } from "react"

import {
  useGetAuditFiltersQuery,
  useGetAuditLogsQuery,
  type AuditLog,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { EyeIcon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { formatDateTime } from "@workspace/ui/lib/format"
import { clientConfig } from "@/config/client-config"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import { StatusBadge, type StatusTone } from "@workspace/ui/components/status-badge"
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@workspace/ui/components/tabs"


function InfoRow({ label, value }: { label: string; value?: unknown }) {
  return (
    <div className="flex flex-wrap gap-2 text-sm">
      <span className="w-28 shrink-0 text-muted-foreground">{label}</span>
      <span className="min-w-0 flex-1 break-all">
        {value === undefined || value === null || value === "" ? "—" : String(value)}
      </span>
    </div>
  )
}

function JsonBlock({ value }: { value?: unknown }) {
  return (
    <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-muted p-3 text-xs">
      {value === undefined || value === null
        ? "—"
        : JSON.stringify(value, null, 2)}
    </pre>
  )
}

function KeyValues({ value }: { value?: Record<string, string> }) {
  const entries = Object.entries(value ?? {})
  if (entries.length === 0) {
    return <p className="text-xs text-muted-foreground">None</p>
  }
  return (
    <div className="space-y-1">
      {entries.map(([key, item]) => (
        <div key={key} className="flex gap-2 text-xs">
          <span className="shrink-0 font-medium">{key}:</span>
          <span className="break-all text-muted-foreground">{item}</span>
        </div>
      ))}
    </div>
  )
}

function statusTone(status?: number): StatusTone {
  if (!status) return "neutral"
  if (status >= 500) return "danger"
  if (status >= 400) return "warning"
  if (status >= 200 && status < 300) return "success"
  return "neutral"
}

function FilterSelect({
  label,
  value,
  values,
  placeholder,
  onChange,
}: {
  label: string
  value?: string
  values: string[]
  placeholder: string
  onChange: (value?: string) => void
}) {
  return (
    <ContainedSelect
      className="w-full md:w-48"
      label={label}
      placeholder={placeholder}
      options={values.map((item) => ({ value: item, label: item }))}
      value={value}
      onValueChange={onChange}
    />
  )
}

export function AuditLogsPage() {
  const [page, setPage] = useState(1)
  const [limit, setLimit] = useState(clientConfig.table.defaultPageSize)
  const [entity, setEntity] = useState<string | undefined>()
  const [action, setAction] = useState<string | undefined>()
  const [status, setStatus] = useState<string | undefined>()
  const [selected, setSelected] = useState<AuditLog | null>(null)

  const { data: filterData } = useGetAuditFiltersQuery()
  const { data, isLoading } = useGetAuditLogsQuery({
    page,
    limit,
    entity: entity || undefined,
    action: action || undefined,
    status: status ? Number(status) : undefined,
  })
  const rows = data?.data ?? []
  const meta = data?.meta ?? {}
  const facets = filterData?.data ?? {}

  function changeFilter(setter: (value?: string) => void, value?: string) {
    setter(value)
    setPage(1)
  }

  const columns: DataTableColumn<AuditLog>[] = [
    {
      key: "action",
      header: "Action",
      value: (row) => row.action,
      render: (row) => <span className="font-medium">{row.action}</span>,
    },
    { key: "entity", header: "Entity" },
    {
      key: "status",
      header: "Status",
      value: (row) => row.status ?? 0,
      render: (row) => (
        <StatusBadge
          label={String(row.status ?? "—")}
          tone={statusTone(row.status)}
        />
      ),
    },
    {
      key: "requestId",
      header: "Request",
      value: (row) => row.requestId ?? "",
      render: (row) => (
        <span className="font-mono text-xs text-muted-foreground">
          {row.requestId?.slice(0, 8) ?? "—"}
        </span>
      ),
    },
    { key: "ip", header: "IP", value: (row) => row.ip ?? "—" },
    {
      key: "createdAt",
      header: "Time",
      value: (row) => row.createdAt,
      render: (row) => (
        <span className="text-xs text-muted-foreground">
          {formatDateTime(row.createdAt)}
        </span>
      ),
    },
    {
      key: "detail",
      header: "",
      render: (row) => (
        <Button
          variant="ghost"
          size="icon"
          title="View audit entry"
          aria-label="View audit entry"
          onClick={() => setSelected(row)}
        >
          <HugeiconsIcon icon={EyeIcon} strokeWidth={2} className="size-4" />
        </Button>
      ),
    },
  ]

  return (
    <div className="w-full space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Audit Log</h2>
        <p className="text-sm text-muted-foreground">
          Security-relevant actions recorded across the workspace.
        </p>
      </div>
      <DataTable
        data={rows}
        config={{
          columns,
          getRowId: (row) => row.id,
          searchable: false,
          pageSizeOptions: clientConfig.table.pageSizeOptions,
          manual: true,
          pagination: {
            page,
            pageSize: limit,
            total: meta.total ?? 0,
            pageCount: meta.totalPages ?? 1,
            onPageChange: setPage,
            onPageSizeChange: (size) => {
              setLimit(size)
              setPage(1)
            },
          },
          emptyMessage: isLoading
            ? clientConfig.table.loadingMessage
            : clientConfig.table.emptyMessage,
          filters: (
            <div className="flex flex-wrap items-center gap-2">
              <FilterSelect
                label="Entity"
                value={entity}
                values={facets.entities ?? []}
                placeholder="All entities"
                onChange={(value) => changeFilter(setEntity, value)}
              />
              <FilterSelect
                label="Action"
                value={action}
                values={facets.actions ?? []}
                placeholder="All actions"
                onChange={(value) => changeFilter(setAction, value)}
              />
              <FilterSelect
                label="Status"
                value={status}
                values={facets.statuses ?? []}
                placeholder="All statuses"
                onChange={(value) => changeFilter(setStatus, value)}
              />
            </div>
          ),
        }}
      />
      <Dialog
        open={selected !== null}
        onOpenChange={(open) => {
          if (!open) setSelected(null)
        }}
      >
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>{selected?.action}</DialogTitle>
            <DialogDescription>
              {selected?.entity} · {selected ? formatDateTime(selected.createdAt) : ""}
            </DialogDescription>
          </DialogHeader>
          {selected ? (
            <Tabs defaultValue="overview">
              <TabsList className="grid h-auto w-full grid-cols-5">
                <TabsTrigger value="overview">Overview</TabsTrigger>
                <TabsTrigger value="request">Request</TabsTrigger>
                <TabsTrigger value="response">Response</TabsTrigger>
                <TabsTrigger value="changes">Changes</TabsTrigger>
                <TabsTrigger value="raw">Raw</TabsTrigger>
              </TabsList>
              <TabsContent value="overview" className="space-y-2">
                <InfoRow label="Action" value={selected.action} />
                <InfoRow label="Entity" value={selected.entity} />
                <InfoRow label="Entity ID" value={selected.entityId} />
                <InfoRow label="User ID" value={selected.userId} />
                <InfoRow label="Tenant ID" value={selected.tenantId} />
                <InfoRow label="Status" value={selected.status} />
                <InfoRow label="Request ID" value={selected.requestId} />
                <InfoRow label="IP" value={selected.ip} />
                <InfoRow label="User agent" value={selected.userAgent} />
                <InfoRow label="Duration" value={selected.metadata?.duration} />
                <InfoRow label="Time" value={formatDateTime(selected.createdAt)} />
              </TabsContent>
              <TabsContent value="request" className="space-y-3">
                <InfoRow label="Method" value={selected.details?.request?.method} />
                <InfoRow label="Path" value={selected.details?.request?.path} />
                <div className="space-y-1">
                  <p className="text-sm font-medium">Query</p>
                  <KeyValues value={selected.details?.request?.query} />
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-medium">Headers</p>
                  <KeyValues value={selected.details?.request?.headers} />
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-medium">Body</p>
                  <JsonBlock value={selected.details?.request?.body} />
                </div>
              </TabsContent>
              <TabsContent value="response" className="space-y-3">
                <InfoRow label="Status" value={selected.details?.response?.status} />
                <div className="space-y-1">
                  <p className="text-sm font-medium">Body</p>
                  <JsonBlock value={selected.details?.response?.body} />
                </div>
              </TabsContent>
              <TabsContent value="changes" className="space-y-3">
                <div className="space-y-1">
                  <p className="text-sm font-medium">Before</p>
                  <JsonBlock value={selected.details?.before} />
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-medium">After</p>
                  <JsonBlock value={selected.details?.after} />
                </div>
              </TabsContent>
              <TabsContent value="raw">
                <JsonBlock value={selected} />
              </TabsContent>
            </Tabs>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}
