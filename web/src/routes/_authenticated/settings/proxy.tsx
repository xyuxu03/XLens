import { createFileRoute } from '@tanstack/react-router'
import { requireSystemAdmin } from '@/features/settings/guard'
import { SettingsProxy } from '@/features/settings/proxy'

export const Route = createFileRoute('/_authenticated/settings/proxy')({
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsProxy,
})
