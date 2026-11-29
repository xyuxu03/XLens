import { z } from 'zod'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { fetchSetupStatus } from '@/api'
import { useAuthStore } from '@/stores/auth-store'
import { SignIn } from '@/features/auth/sign-in'

const searchSchema = z.object({
  redirect: z.string().optional(),
})

export const Route = createFileRoute('/(auth)/sign-in')({
  beforeLoad: async () => {
    const status = await fetchSetupStatus()
    if (!status.initialized) throw redirect({ to: '/sign-up' })
    const { auth } = useAuthStore.getState()
    if (auth.accessToken && auth.user) {
      throw redirect({ to: '/dashboard' })
    }
  },
  component: SignIn,
  validateSearch: searchSchema,
})
