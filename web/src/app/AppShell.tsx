import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useRouter, useRouterState } from '@tanstack/react-router'
import { useState } from 'react'
import { Cpu, Globe, Plus, KeyRound, LogOut, type LucideIcon, Puzzle, Settings, ShieldCheck, UploadCloud, Users } from 'lucide-react'
import { api, setCsrf, unwrap } from '@/api/client'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
} from '@/components/ui/sidebar'
import { useLive } from '@/live/useLive'
import { hasRole, useOrgId, useSession } from './session'
import { panelsQuery } from '@/api/panels'
import { NewPanelDialog } from '@/features/panels/NewPanelDialog'
import { iconOf } from '@/features/panels/icons'
import { extensionNav, type NavItem } from '@/extensions'
import { Mark, Wordmark } from '@/components/logo'
import { UpdateBanner } from '@/features/settings/UpdateBanner'

type Item = NavItem & { icon: LucideIcon; public?: boolean; publicControls?: boolean }

// Admin pages are added here; extensions add theirs with registerNavItems.
const fleet: Item[] = [
  { to: '/devices', label: 'Devices', icon: Cpu },
  { to: '/ota', label: 'OTA', icon: UploadCloud },
]
const account: Item[] = [
  { to: '/users', label: 'Users', minRole: 'admin', icon: Users },
  { to: '/tokens', label: 'API tokens', icon: KeyRound },
  { to: '/settings', label: 'Settings', icon: Settings },
  { to: '/security', label: 'Security log', minRole: 'admin', icon: ShieldCheck },
]

export function AppShell() {
  useLive()
  const session = useSession()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const allowed = (n: NavItem) => !n.minRole || hasRole(session, n.minRole)
  const orgId = useOrgId()
  const panels = useQuery(panelsQuery(orgId)).data ?? []
  const canMake = hasRole(session, 'operator')
  const [making, setMaking] = useState(false)
  const panelItems: Item[] = [...panels].sort((a, b) => a.position - b.position).map((p) => ({ to: `/panels/${p.id}`, label: p.name, icon: iconOf(p.icon), public: p.public, publicControls: p.public_controls }))
  const groups: [string, Item[]][] = [
    ['Fleet', fleet.filter(allowed)],
    ...(panelItems.length || canMake ? [['Panels', panelItems] as [string, Item[]]] : []),
    ['Extensions', extensionNav().filter(allowed).map((n) => ({ ...n, icon: Puzzle }))],
    ['Account', account.filter(allowed)],
  ]
  const current = groups.flatMap(([, items]) => items).find((n) => path === n.to || path.startsWith(`${n.to}/`))
  const qc = useQueryClient()
  const router = useRouter()
  const logout = useMutation({
    mutationFn: async () => unwrap(await api.POST('/api/v1/auth/logout')),
    onSettled: async () => {
      setCsrf('')
      await router.navigate({ to: '/login', search: {} })
      qc.clear()
    },
  })

  return (
    <SidebarProvider className="isolate">
      <Sidebar collapsible="icon">
        <SidebarHeader>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton size="lg" className="h-14 gap-2.5" render={<Link to="/devices" />}>
                <span className="flex size-9 shrink-0 items-center justify-center text-sidebar-primary group-data-[collapsible=icon]:size-8">
                  <Mark className="size-full!" />
                </span>
                <Wordmark className="h-5! w-auto! text-sidebar-accent-foreground" />
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>
        <SidebarContent>
          <nav aria-label="Main">
            {groups
              .filter(([label, items]) => items.length > 0 || label === 'Panels')
              .map(([label, items]) => (
                <SidebarGroup key={label}>
                  <SidebarGroupLabel>{label}</SidebarGroupLabel>
                  <SidebarGroupContent>
                    <SidebarMenu>
                      {items.map((n) => (
                        <SidebarMenuItem key={n.to}>
                          <SidebarMenuButton isActive={n === current} tooltip={n.label} render={<Link to={n.to as '/'} />}>
                            <n.icon />
                            <span>{n.label}</span>
                          </SidebarMenuButton>
                          {n.public && (
                            <SidebarMenuBadge>
                              <span role="img" aria-label={n.publicControls ? 'Public controls' : 'Public'} title={n.publicControls ? 'Public link with public controls' : 'Public link'}>
                                <Globe aria-hidden className={n.publicControls ? 'size-3.5 text-warning-foreground' : 'size-3.5'} />
                              </span>
                            </SidebarMenuBadge>
                          )}
                        </SidebarMenuItem>
                      ))}
                      {label === 'Panels' && canMake && (
                        <SidebarMenuItem>
                          <SidebarMenuButton tooltip="New panel" onClick={() => setMaking(true)}>
                            <Plus />
                            <span>New panel</span>
                          </SidebarMenuButton>
                        </SidebarMenuItem>
                      )}
                    </SidebarMenu>
                  </SidebarGroupContent>
                </SidebarGroup>
              ))}
          </nav>
        </SidebarContent>
        <SidebarFooter>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton aria-label="Sign out" tooltip="Sign out" onClick={() => logout.mutate()} disabled={logout.isPending}>
                <LogOut />
                <span className="flex min-w-0 flex-col leading-tight">
                  <span className="truncate text-sidebar-accent-foreground">{session.user.email}</span>
                  <span className="text-xs">Sign out</span>
                </span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>
      <SidebarInset>
        <header className="sticky top-0 z-10 flex h-12 items-center gap-2 border-b bg-background/80 px-4 backdrop-blur">
          <SidebarTrigger className="-ms-1" />
          <span className="font-medium text-sm">{current?.label ?? 'Machiot'}</span>
        </header>
        <main className="flex-1 p-4 md:p-6">
          <UpdateBanner />
          <Outlet />
        </main>
      </SidebarInset>
      <NewPanelDialog open={making} onOpenChange={setMaking} />
    </SidebarProvider>
  )
}
