import { createFileRoute } from '@tanstack/react-router'
import { SettingsCDN } from '@/features/settings/cdn'
import { requireSystemAdmin } from '@/features/settings/guard'

export const Route = createFileRoute('/_authenticated/settings/cdn')({
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsCDN,
})
