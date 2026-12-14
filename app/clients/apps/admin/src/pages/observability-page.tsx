import { useMemo, useState } from "react"

import { useGetObservabilityMetricsQuery } from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import {
  GlobeIcon,
  HistoryIcon,
  Time04Icon,
} from "@hugeicons/core-free-icons"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"
import { formatNumber, formatPercent } from "@workspace/ui/lib/format"

type Window = "15m" | "1h" | "6h" | "24h"

function MetricCard({
  label,
  value,
  detail,
  icon,
  loading,
}: {
  label: string
  value: string
  detail?: string
  icon: typeof GlobeIcon
  loading: boolean
}) {
  return (
    <div className="rounded-lg border border-border p-4">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm text-muted-foreground">{label}</span>
        <HugeiconsIcon icon={icon} strokeWidth={2} className="size-4 text-muted-foreground" />
      </div>
      <div className="mt-2 text-2xl font-semibold">
        {loading ? <Skeleton className="h-8 w-20" /> : value}
      </div>
      {detail ? <p className="mt-1 text-xs text-muted-foreground">{detail}</p> : null}
    </div>
  )
}

export function ObservabilityPage() {
  const [window, setWindow] = useState<Window>("1h")
  const { data, isLoading, isError } = useGetObservabilityMetricsQuery({ window })
  const metrics = data?.data
  const statusTotal = metrics
    ? metrics.status.informational +
      metrics.status.success +
      metrics.status.redirect +
      metrics.status.clientError +
      metrics.status.serverError
    : 0
  const maxPoint = useMemo(
    () => Math.max(...(metrics?.series.map((point) => point.p99Ms) ?? [1]), 1),
    [metrics?.series],
  )
  const routeRows = metrics?.routes ?? []
  const routeColumns: DataTableColumn<(typeof routeRows)[number]>[] = [
    {
      key: "route",
      header: "Route",
      value: (row) => row.route,
      render: (row) => <span className="font-mono text-xs">{row.route}</span>,
      sortable: true,
    },
    { key: "total", header: "Requests", value: (row) => row.total, sortable: true },
    {
      key: "errorRate",
      header: "Error rate",
      value: (row) => row.errorRate,
      render: (row) => formatPercent(row.errorRate),
      sortable: true,
    },
    {
      key: "p50Ms",
      header: "P50",
      value: (row) => row.p50Ms,
      render: (row) => `${formatNumber(row.p50Ms)} ms`,
      sortable: true,
    },
    {
      key: "p95Ms",
      header: "P95",
      value: (row) => row.p95Ms,
      render: (row) => `${formatNumber(row.p95Ms)} ms`,
      sortable: true,
    },
    {
      key: "p99Ms",
      header: "P99",
      value: (row) => row.p99Ms,
      render: (row) => `${formatNumber(row.p99Ms)} ms`,
      sortable: true,
    },
  ]

  return (
    <div className="w-full space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold">Observability</h2>
          <p className="text-sm text-muted-foreground">
            Request health, latency percentiles, and status analytics.
          </p>
        </div>
        <ContainedSelect
          className="w-44"
          label="Window"
          options={[
            { value: "15m", label: "Last 15 minutes" },
            { value: "1h", label: "Last hour" },
            { value: "6h", label: "Last 6 hours" },
            { value: "24h", label: "Last 24 hours" },
          ]}
          value={window}
          onValueChange={(value) => setWindow((value ?? "1h") as Window)}
        />
      </div>

      {isError ? (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-4 text-sm">
          Observability metrics are unavailable for this account or service.
        </div>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <MetricCard label="Requests" value={formatNumber(metrics?.total)} icon={GlobeIcon} loading={isLoading} />
        <MetricCard label="P50 latency" value={`${formatNumber(metrics?.latency.p50Ms)} ms`} icon={Time04Icon} loading={isLoading} />
        <MetricCard label="P95 latency" value={`${formatNumber(metrics?.latency.p95Ms)} ms`} icon={Time04Icon} loading={isLoading} />
        <MetricCard label="P99 latency" value={`${formatNumber(metrics?.latency.p99Ms)} ms`} icon={Time04Icon} loading={isLoading} />
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <section className="rounded-lg border border-border p-4">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="font-semibold">Request status</h3>
              <p className="text-xs text-muted-foreground">Distribution for the selected window.</p>
            </div>
            <StatusBadge
              label={metrics && statusTotal > 0 ? formatPercent((metrics.status.serverError / statusTotal) * 100) + " 5xx" : "—"}
              tone={metrics && statusTotal > 0 && metrics.status.serverError / statusTotal > 0.01 ? "danger" : "success"}
            />
          </div>
          <div className="mt-5 space-y-3">
            {[
              ["2xx", metrics?.status.success ?? 0, "bg-emerald-500"],
              ["3xx", metrics?.status.redirect ?? 0, "bg-blue-500"],
              ["4xx", metrics?.status.clientError ?? 0, "bg-amber-500"],
              ["5xx", metrics?.status.serverError ?? 0, "bg-red-500"],
            ].map(([label, count, color]) => {
              const value = Number(count)
              const percent = statusTotal ? (value / statusTotal) * 100 : 0
              return (
                <div key={label} className="space-y-1">
                  <div className="flex justify-between text-xs">
                    <span>{label}</span>
                    <span className="text-muted-foreground">
                      {formatNumber(value)} · {formatPercent(percent)}
                    </span>
                  </div>
                  <div className="h-2 overflow-hidden rounded-full bg-muted">
                    <div className={`h-full ${color}`} style={{ width: `${percent}%` }} />
                  </div>
                </div>
              )
            })}
          </div>
        </section>

        <section className="rounded-lg border border-border p-4">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="font-semibold">P99 latency trend</h3>
              <p className="text-xs text-muted-foreground">Minute buckets, upper-bound histogram estimate.</p>
            </div>
            <HugeiconsIcon icon={HistoryIcon} strokeWidth={2} className="size-4 text-muted-foreground" />
          </div>
          <div className="mt-5 flex h-32 items-end gap-1">
            {(metrics?.series ?? []).map((point) => (
              <div
                key={point.timestamp}
                title={`${formatNumber(point.p99Ms)} ms`}
                className="min-w-1 flex-1 rounded-t bg-primary/70"
                style={{ height: `${Math.max((point.p99Ms / maxPoint) * 100, 3)}%` }}
              />
            ))}
            {!metrics?.series.length && <p className="w-full text-center text-sm text-muted-foreground">No request data yet.</p>}
          </div>
        </section>
      </div>

      <div>
        <h2 className="text-lg font-semibold">Route performance</h2>
        <p className="text-sm text-muted-foreground">
          Highest-volume routes in the selected window.
        </p>
      </div>
      <DataTable
        data={routeRows}
        config={{
          columns: routeColumns,
          getRowId: (row) => row.route,
          searchable: false,
          pageSize: 10,
          emptyMessage: "No route data yet.",
        }}
      />
    </div>
  )
}
