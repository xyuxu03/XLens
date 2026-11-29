import { createFileRoute } from '@tanstack/react-router'
import { requireSystemAdmin } from '@/features/settings/guard'
import { SettingsUsers } from '@/features/settings/users'

export const Route = createFileRoute('/_authenticated/settings/users')({
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsUsers,
})
