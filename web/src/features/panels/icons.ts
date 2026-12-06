// The icons a panel can pick; the server stores the name only.
import { Activity, Droplets, Factory, Gauge, Home, LayoutGrid, Lightbulb, Sprout, Thermometer, Zap, type LucideIcon } from 'lucide-react'

export const icons: Record<string, LucideIcon> = {
  'layout-grid': LayoutGrid, sprout: Sprout, thermometer: Thermometer, droplets: Droplets, zap: Zap,
  lightbulb: Lightbulb, gauge: Gauge, activity: Activity, home: Home, factory: Factory,
}
export const iconOf = (name: string): LucideIcon => icons[name] ?? LayoutGrid
