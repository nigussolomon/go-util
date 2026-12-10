"use client"

import * as React from "react"
import { cn } from "cn"

import { Button } from "@workspace/ui/components/button"
import { Checkbox } from "@workspace/ui/components/checkbox"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@workspace/ui/components/dropdown-menu"
import { Input } from "@workspace/ui/components/input"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@workspace/ui/components/table"

export type DataTableColumn<T> = {
  key: string
  header: string
  /** Used for search and sorting. Defaults to row[key]. */
  value?: (row: T) => string | number | null | undefined
  render?: (row: T) => React.ReactNode
  sortable?: boolean
  align?: "left" | "center" | "right"
  className?: string
  hiddenByDefault?: boolean
}

export type DataTablePagination = {
  page: number
  pageSize: number
  total: number
  pageCount: number
  onPageChange: (page: number) => void
  onPageSizeChange?: (size: number) => void
}

export type DataTableConfig<T> = {
  columns: DataTableColumn<T>[]
  getRowId: (row: T) => string | number
  pageSize?: number
  pageSizeOptions?: number[]
  searchable?: boolean
  searchPlaceholder?: string
  selectable?: boolean
  emptyMessage?: string
  onSelectionChange?: (rows: T[]) => void
  /** Controlled search (server-side filtering). */
  search?: string
  onSearchChange?: (value: string) => void
  /** Controlled pagination (server-side paging). */
  pagination?: DataTablePagination
  /** True when data is already filtered/sorted/paged by the server. */
  manual?: boolean
  /** True when search is applied by the server; skip client-side filtering. */
  searchServerSide?: boolean
}

type SortState = { key: string; direction: "asc" | "desc" } | null

function NaBadge() {
  return (
    <span className="rounded-md bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
      N/A
    </span>
  )
}

function isEmpty(value: unknown) {
  return (
    value === null ||
    value === undefined ||
    (typeof value === "string" && value.trim() === "")
  )
}

function cellValue<T>(row: T, column: DataTableColumn<T>) {
  if (column.value) return column.value(row)
  const value = (row as Record<string, unknown>)[column.key]
  return typeof value === "string" || typeof value === "number"
    ? value
    : value == null
      ? ""
      : String(value)
}

export function DataTable<T>({
  data,
  config,
  className,
  toolbar,
}: {
  data: T[]
  config: DataTableConfig<T>
  className?: string
  toolbar?: React.ReactNode
}) {
  const {
    columns,
    getRowId,
    pageSize: initialPageSize = 10,
    pageSizeOptions = [10, 25, 50],
    searchable = true,
    searchPlaceholder = "Search…",
    selectable = false,
    emptyMessage = "No results found.",
    onSelectionChange,
    search: controlledSearch,
    onSearchChange,
    pagination,
    manual = false,
    searchServerSide = false,
  } = config

  const [internalSearch, setInternalSearch] = React.useState("")
  const [sort, setSort] = React.useState<SortState>(null)
  const [internalPage, setInternalPage] = React.useState(1)
  const [internalPageSize, setInternalPageSize] = React.useState(initialPageSize)
  const [selected, setSelected] = React.useState<Set<string | number>>(new Set())
  const [visible, setVisible] = React.useState<Record<string, boolean>>(() =>
    Object.fromEntries(
      columns.map((column) => [column.key, !column.hiddenByDefault]),
    ),
  )

  const search = controlledSearch ?? internalSearch
  const page = pagination?.page ?? internalPage
  const pageSize = pagination?.pageSize ?? internalPageSize

  const activeColumns = React.useMemo(
    () => columns.filter((column) => visible[column.key] !== false),
    [columns, visible],
  )

  const filtered = React.useMemo(() => {
    if (manual || searchServerSide) return data
    const term = search.trim().toLowerCase()
    if (!term) return data
    return data.filter((row) =>
      columns.some((column) =>
        String(cellValue(row, column)).toLowerCase().includes(term),
      ),
    )
  }, [data, columns, search, manual, searchServerSide])

  const sorted = React.useMemo(() => {
    if (!sort || manual) return filtered
    const column = columns.find((item) => item.key === sort.key)
    if (!column) return filtered
    const factor = sort.direction === "asc" ? 1 : -1
    return [...filtered].sort((a, b) => {
      const left = cellValue(a, column)
      const right = cellValue(b, column)
      if (typeof left === "number" && typeof right === "number") {
        return (left - right) * factor
      }
      return String(left).localeCompare(String(right)) * factor
    })
  }, [filtered, columns, sort, manual])

  const pageCount = pagination?.pageCount ?? Math.max(1, Math.ceil(sorted.length / pageSize))
  const total = pagination?.total ?? sorted.length
  const rows = React.useMemo(
    () =>
      manual
        ? sorted
        : sorted.slice((page - 1) * pageSize, page * pageSize),
    [sorted, manual, page, pageSize],
  )

  React.useEffect(() => {
    if (!manual) setInternalPage(1)
  }, [search, sort, pageSize, manual])

  React.useEffect(() => {
    if (!manual && internalPage > pageCount) setInternalPage(pageCount)
  }, [internalPage, pageCount, manual])

  const notifySelection = React.useCallback(
    (next: Set<string | number>) => {
      if (!onSelectionChange) return
      onSelectionChange(data.filter((row) => next.has(getRowId(row))))
    },
    [data, getRowId, onSelectionChange],
  )

  function changeSearch(value: string) {
    if (onSearchChange) onSearchChange(value)
    else setInternalSearch(value)
  }

  function changePage(next: number) {
    if (pagination) pagination.onPageChange(next)
    else setInternalPage(next)
  }

  function changePageSize(size: number) {
    if (pagination?.onPageSizeChange) pagination.onPageSizeChange(size)
    else setInternalPageSize(size)
  }

  const allSelected = rows.length > 0 && rows.every((row) => selected.has(getRowId(row)))

  function toggleSort(key: string) {
    setSort((current) => {
      if (!current || current.key !== key) return { key, direction: "asc" }
      if (current.direction === "asc") return { key, direction: "desc" }
      return null
    })
  }

  function toggleRow(id: string | number) {
    setSelected((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      notifySelection(next)
      return next
    })
  }

  function toggleAll() {
    setSelected((current) => {
      const next = new Set(current)
      if (allSelected) rows.forEach((row) => next.delete(getRowId(row)))
      else rows.forEach((row) => next.add(getRowId(row)))
      notifySelection(next)
      return next
    })
  }

  const start = total === 0 ? 0 : (page - 1) * pageSize + 1
  const end = Math.min(page * pageSize, total)

  return (
    <div className={cn("w-full space-y-4", className)}>
      <div className="flex flex-wrap items-center gap-2">
        {searchable ? (
          <Input
            value={search}
            onChange={(event) => changeSearch(event.target.value)}
            placeholder={searchPlaceholder}
            className="h-9 w-full max-w-sm"
          />
        ) : null}
        {toolbar}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" className="ml-auto">
              Columns
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>Visible columns</DropdownMenuLabel>
            <DropdownMenuSeparator />
            {columns.map((column) => (
              <DropdownMenuCheckboxItem
                key={column.key}
                checked={visible[column.key] !== false}
                onCheckedChange={(checked) =>
                  setVisible((current) => ({ ...current, [column.key]: checked }))
                }
                onSelect={(event) => event.preventDefault()}
              >
                {column.header}
              </DropdownMenuCheckboxItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      {selectable && selected.size > 0 ? (
        <p className="text-sm text-muted-foreground">
          {selected.size} row{selected.size === 1 ? "" : "s"} selected
        </p>
      ) : null}

      <div className="overflow-hidden rounded-xl border">
        <Table>
          <TableHeader className="bg-muted/50">
            <TableRow className="hover:bg-transparent">
              {selectable ? (
                <TableHead className="w-10 pl-4">
                  <Checkbox
                    checked={allSelected}
                    onCheckedChange={toggleAll}
                    aria-label="Select all rows on this page"
                  />
                </TableHead>
              ) : null}
              {activeColumns.map((column) => (
                <TableHead
                  key={column.key}
                  className={cn(
                    column.align === "right" && "text-right",
                    column.align === "center" && "text-center",
                  )}
                >
                  {column.sortable ? (
                    <button
                      type="button"
                      className="inline-flex items-center gap-1 hover:text-foreground"
                      onClick={() => toggleSort(column.key)}
                    >
                      {column.header}
                      <span className="text-xs text-muted-foreground">
                        {sort?.key === column.key
                          ? sort.direction === "asc"
                            ? "↑"
                            : "↓"
                          : "↕"}
                      </span>
                    </button>
                  ) : (
                    column.header
                  )}
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.length === 0 ? (
              <TableRow className="hover:bg-transparent">
                <TableCell
                  colSpan={activeColumns.length + (selectable ? 1 : 0)}
                  className="h-24 text-center text-muted-foreground"
                >
                  {emptyMessage}
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => {
                const id = getRowId(row)
                return (
                  <TableRow key={id} data-selected={selected.has(id)}>
                    {selectable ? (
                      <TableCell className="pl-4">
                        <Checkbox
                          checked={selected.has(id)}
                          onCheckedChange={() => toggleRow(id)}
                          aria-label={`Select row ${id}`}
                        />
                      </TableCell>
                    ) : null}
                    {activeColumns.map((column) => {
                      const value = cellValue(row, column)
                      const rendered = column.render?.(row)
                      const content = column.render
                        ? isEmpty(rendered)
                          ? <NaBadge />
                          : rendered
                        : isEmpty(value)
                          ? <NaBadge />
                          : String(value)
                      return (
                        <TableCell
                          key={column.key}
                          className={cn(
                            column.align === "right" && "text-right",
                            column.align === "center" && "text-center",
                            column.className,
                          )}
                        >
                          {content}
                        </TableCell>
                      )
                    })}
                  </TableRow>
                )
              })
            )}
          </TableBody>
        </Table>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted-foreground">
        <span>
          {start}–{end} of {total}
        </span>
        <div className="flex items-center gap-2">
          <span>Per page</span>
          <div className="flex items-center gap-1">
            {pageSizeOptions.map((size) => (
              <Button
                key={size}
                variant={pageSize === size ? "secondary" : "ghost"}
                size="sm"
                onClick={() => changePageSize(size)}
              >
                {size}
              </Button>
            ))}
          </div>
          <span className="ml-2">
            Page {page} of {pageCount}
          </span>
          <Button
            variant="outline"
            size="sm"
            disabled={page <= 1}
            onClick={() => changePage(page - 1)}
          >
            Previous
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={page >= pageCount}
            onClick={() => changePage(page + 1)}
          >
            Next
          </Button>
        </div>
      </div>
    </div>
  )
}
