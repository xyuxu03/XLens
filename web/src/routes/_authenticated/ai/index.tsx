import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { AIWorkbench } from '@/features/ai'
import { AI_TABS } from '@/features/ai/utils'

/** AI 工作台 URL：当前 Tab 与项目过滤，可刷新/分享保持 */
const aiSearchSchema = z.object({
  tab: z.enum(AI_TABS).optional().catch('chat'),
  project_id: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/ai/')({
  validateSearch: aiSearchSchema,
  component: AIWorkbench,
})
