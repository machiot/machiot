import type { AnyRoute } from '@tanstack/react-router'
import type { ComponentType } from 'react'
import type { Role } from '@/api/auth'

/** NavItem is one link in the main nav; minRole hides it from lower roles (the server still enforces). */
export type NavItem = { to: string; label: string; minRole?: Role }

/** SettingsPanel is one section of /settings. */
export type SettingsPanel = { id: string; title: string; minRole?: Role; component: ComponentType }

const routes: AnyRoute[] = []
const navItems: NavItem[] = []
const panels: SettingsPanel[] = []

// The SaaS frontend calls these before createApp. The core registers nothing.

/** registerRoutes adds signed-in pages. Create each with getParentRoute: () => authedRoute. */
export const registerRoutes = (r: AnyRoute[]): void => void routes.push(...r)
export const registerNavItems = (items: NavItem[]): void => void navItems.push(...items)
export const registerSettingsPanels = (p: SettingsPanel[]): void => void panels.push(...p)

export const extensionRoutes = (): readonly AnyRoute[] => routes
export const extensionNav = (): readonly NavItem[] => navItems
export const extensionPanels = (): readonly SettingsPanel[] => panels
