"use client"

import { useState, type FormEvent } from "react"

import {
  useCreateApiKeyMutation,
  useGetRolesQuery,
  useListApiKeysQuery,
  useRevokeApiKeyMutation,
  useRotateApiKeyMutation,
  type ApiKey,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { PlusSignIcon, Refresh01Icon, TrashIcon } from "@hugeicons/core-free-icons"
import { Can } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import { ContainedMultiSelect } from "@workspace/ui/components/contained-multi-select"
import { DatePicker } from "@workspace/ui/components/date-picker"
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
import { useToast } from "@workspace/ui/components/toaster"
import { clientConfig } from "@/config/client-config"
import { formatDateTime, formatEmpty } from "@workspace/ui/lib/format"

export function ApiKeysPage() {
  const toast = useToast()
  const [formOpen, setFormOpen] = useState(false)
  const [name, setName] = useState("")
  const [expiresAt, setExpiresAt] = useState("")
  const [allowedHosts, setAllowedHosts] = useState("")
  const [roleIds, setRoleIds] = useState<number[]>([])
  const [createdKey, setCreatedKey] = useState<string | null>(null)
  const [rotatedKey, setRotatedKey] = useState<string | null>(null)
  const [search, setSearch] = useState("")
  const [expiry, setExpiry] = useState("all")

  const { data, isLoading } = useListApiKeysQuery()
  const { data: roles } = useGetRolesQuery({ type: "api" })
  const [createKey, { isLoading: creating }] = useCreateApiKeyMutation()
  const [revokeKey, { isLoading: revoking }] = useRevokeApiKeyMutation()
  const [rotateKey, { isLoading: rotating }] = useRotateApiKeyMutation()

  const allRows = data?.data ?? []
  const now = Date.now()
  const rows = allRows.filter((key) => {
    if (!key.expiresAt) return expiry === "all" || expiry === "none"
    if (expiry === "none") return false
    const remaining = new Date(key.expiresAt).getTime() - now
    if (expiry === "expired") return remaining <= 0
    if (expiry === "soon") return remaining > 0 && remaining <= 7 * 86400000
    return true
  })
  const availableRoles = (roles?.data ?? []).filter((role) => role.type === "api")

  async function create(event: FormEvent) {
    event.preventDefault()
    try {
      const result = await createKey({
        name,
        roleIds,
        ...(expiresAt ? { expiresAt: new Date(expiresAt).toISOString() } : {}),
        allowedHosts: allowedHosts
          .split(",")
          .map((host) => host.trim())
          .filter(Boolean),
      }).unwrap()
      setCreatedKey(result.data?.key ?? null)
      setName("")
      setExpiresAt("")
      setAllowedHosts("")
      setRoleIds([])
      toast.success("API key created — copy the secret now")
    } catch {
      toast.error("Could not create API key")
    }
  }

  async function revoke(key: ApiKey) {
    try {
      await revokeKey(key.id).unwrap()
      toast.success("API key revoked")
    } catch {
      toast.error("Could not revoke API key")
    }
  }

  const columns: DataTableColumn<ApiKey>[] = [
    {
      key: "name",
      header: "Name",
      value: (row) => row.name,
    },
    {
      key: "prefix",
      header: "Prefix",
      value: (row) => row.prefix,
      render: (row) => <span className="font-mono text-xs">{row.prefix}…</span>,
    },
    {
      key: "createdAt",
      header: "Created",
      value: (row) => row.createdAt,
      render: (row) => formatDateTime(row.createdAt),
    },
    {
      key: "expiresAt",
      header: "Expires",
      value: (row) => row.expiresAt ?? "",
      render: (row) => formatEmpty(formatDateTime(row.expiresAt), "Never"),
    },
    {
      key: "hosts",
      header: "Allowed hosts",
      value: (row) => (row.allowedHosts ?? []).join(" "),
      render: (row) =>
        row.allowedHosts?.length
          ? row.allowedHosts.join(", ")
          : "All hosts",
    },
    {
      key: "actions",
      header: "",
      render: (row) => (
        <div className="flex justify-end">
          <Can permission="admin.access" mutation>
            <Button
              variant="ghost"
              size="icon-sm"
              title="Rotate key"
              aria-label="Rotate API key"
              disabled={rotating}
              onClick={async () => {
                try {
                  const result = await rotateKey(row.id).unwrap()
                  setRotatedKey(result.data?.key ?? null)
                  toast.success("Key rotated", "Copy the new secret now.")
                } catch {
                  toast.error("Could not rotate key")
                }
              }}
            >
              <HugeiconsIcon icon={Refresh01Icon} strokeWidth={2} className="size-4" />
            </Button>
          </Can>
          <Can permission="admin.access" mutation>
            <Button
              variant="ghost"
              size="icon-sm"
              title="Revoke key"
              aria-label="Revoke API key"
              disabled={revoking}
              onClick={() => revoke(row)}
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
        <h2 className="text-lg font-semibold">API keys</h2>
        <p className="text-sm text-muted-foreground">
          Create and revoke keys for server-to-server access.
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
            searchPlaceholder: "Search keys…",
            filters: (
              <ContainedSelect
                className="w-full md:w-48"
                label="Expiry"
                value={expiry}
                onValueChange={setExpiry}
                options={[
                  { value: "all", label: "All keys" },
                  { value: "none", label: "No expiry" },
                  { value: "soon", label: "Expiring in 7 days" },
                  { value: "expired", label: "Expired" },
                ]}
              />
            ),
            emptyMessage: clientConfig.table.emptyMessage,
            actions: (
              <Can permission="admin.access" mutation>
                <Button onClick={() => setFormOpen(true)}>
                  <HugeiconsIcon icon={PlusSignIcon} strokeWidth={2} className="size-4" />
                  Add key
                </Button>
              </Can>
            ),
          }}
        />
      )}

      <Dialog
        open={formOpen}
        onOpenChange={(open) => {
          if (!open) {
            setFormOpen(false)
            setCreatedKey(null)
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{createdKey ? "API key created" : "Create API key"}</DialogTitle>
            <DialogDescription>
              {createdKey
                ? "Copy this secret now — it will not be shown again."
                : "The secret is shown once after creation."}
            </DialogDescription>
          </DialogHeader>
          {createdKey ? (
            <div className="space-y-3">
              <code className="block break-all rounded-md border border-border bg-muted p-3 text-xs">
                {createdKey}
              </code>
              <DialogFooter>
                <Button
                  onClick={() => {
                    setCreatedKey(null)
                    setFormOpen(false)
                  }}
                >
                  Done
                </Button>
              </DialogFooter>
            </div>
          ) : (
            <form onSubmit={create} className="space-y-4">
              <ContainedField
                label="Name"
                required
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder="ci-deploy-key"
              />
              <DatePicker
                label="Expires at"
                value={expiresAt || undefined}
                onChange={(value) => setExpiresAt(value)}
                placeholder="Optional"
                withTime
              />
              <ContainedField
                label="Allowed hosts"
                value={allowedHosts}
                onChange={(event) => setAllowedHosts(event.target.value)}
                placeholder="example.com, *.example.org"
              />
              <ContainedMultiSelect
                label="Roles"
                placeholder="Select API roles"
                value={roleIds.map(String)}
                onValueChange={(values) => setRoleIds(values.map(Number))}
                options={availableRoles.map((role) => ({
                  value: String(role.id),
                  label: role.name,
                  description: role.description,
                }))}
              />
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setFormOpen(false)}>
                  Cancel
                </Button>
                <Button type="submit" disabled={creating || !name}>
                  {creating ? "Creating…" : "Create key"}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>
      <Dialog open={rotatedKey !== null} onOpenChange={(open) => !open && setRotatedKey(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>New API key secret</DialogTitle>
            <DialogDescription>
              Copy this secret now — it will not be shown again.
            </DialogDescription>
          </DialogHeader>
          <code className="block break-all rounded-lg border border-border bg-muted p-3 text-xs">
            {rotatedKey}
          </code>
          <DialogFooter>
            <Button onClick={() => setRotatedKey(null)}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
