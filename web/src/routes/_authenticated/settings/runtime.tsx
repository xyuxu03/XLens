import { createFileRoute } from '@tanstack/react-router'
import { requireSystemAdmin } from '@/features/settings/guard'
import { SettingsRuntime } from '@/features/settings/runtime'

export const Route = createFileRoute('/_authenticated/settings/runtime')({
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsRuntime,
})
