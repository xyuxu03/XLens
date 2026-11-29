import { createFileRoute } from '@tanstack/react-router'
import { Settings } from '@/features/settings'
import { requireSettingsAccess } from '@/features/settings/guard'

export const Route = createFileRoute('/_authenticated/settings')({
  beforeLoad: () => requireSettingsAccess(),
  component: Settings,
})
