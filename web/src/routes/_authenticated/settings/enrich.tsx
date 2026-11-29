import { createFileRoute } from '@tanstack/react-router'
import { SettingsEnrich } from '@/features/settings/enrich'
import { requireSystemAdmin } from '@/features/settings/guard'

export const Route = createFileRoute('/_authenticated/settings/enrich')({
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsEnrich,
})
