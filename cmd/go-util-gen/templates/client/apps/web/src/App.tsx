import { AuthProvider, ProtectedRoute, useAuth } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"

function Dashboard() {
  const { user, logout } = useAuth()
  return (
    <div className="flex min-h-svh flex-col gap-4 p-6 text-sm">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="font-medium">Project ready!</h1>
          <p className="text-muted-foreground">Signed in as {user?.email ?? "user"}.</p>
        </div>
        <Button variant="outline" onClick={() => void logout()}>Sign out</Button>
      </div>
      <p>Use @workspace/api RTK Query hooks for all server integrations.</p>
    </div>
  )
}

export function App() {
  return (
    <AuthProvider>
      <ProtectedRoute>
        <Dashboard />
      </ProtectedRoute>
    </AuthProvider>
  )
}
