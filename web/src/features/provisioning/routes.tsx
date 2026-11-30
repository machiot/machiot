import { createRoute } from '@tanstack/react-router'
import { authedRoute } from '@/app/root'
import { AddDevicePage } from './AddDevicePage'

export const addDeviceRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/devices/new',
  component: AddDevicePage,
})
