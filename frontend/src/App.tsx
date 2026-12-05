import { Navigate, Outlet, Route, Routes, useLocation } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { useAuth } from '@/store/auth'
import { Toaster } from '@/lib/toast'
import { AppShell } from '@/components/layout/AppShell'
import { Dashboard } from '@/views/Dashboard'
import { Login } from '@/views/Login'
import { Configs } from '@/views/Configs'
import { Tasks } from '@/views/Tasks'
import { Keys } from '@/views/Keys'
import { Proxies } from '@/views/Proxies'
import { Presets } from '@/views/Presets'
import { Logs } from '@/views/Logs'
import { Settings } from '@/views/Settings'

function BootSplash() {
  return (
    <div className="grid min-h-dvh place-items-center">
      <Loader2 className="size-5 animate-spin text-muted-foreground" aria-label="正在加载" />
    </div>
  )
}

function RequireAuth() {
  const { authenticated, ready } = useAuth()
  const location = useLocation()
  if (!ready) return <BootSplash />
  if (!authenticated) return <Navigate to="/login" replace state={{ from: location.pathname }} />
  return <Outlet />
}

function LoginRoute() {
  const { authenticated, ready } = useAuth()
  if (!ready) return <BootSplash />
  if (authenticated) return <Navigate to="/" replace />
  return <Login />
}

export function App() {
  return (
    <>
      <Routes>
        <Route path="/login" element={<LoginRoute />} />
        <Route element={<RequireAuth />}>
          <Route element={<AppShell />}>
            <Route index element={<Dashboard />} />
            <Route path="configs" element={<Configs />} />
            <Route path="tasks" element={<Tasks />} />
            <Route path="keys" element={<Keys />} />
            <Route path="proxies" element={<Proxies />} />
            <Route path="presets" element={<Presets />} />
            <Route path="logs" element={<Logs />} />
            <Route path="settings" element={<Settings />} />
          </Route>
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
      <Toaster />
    </>
  )
}
