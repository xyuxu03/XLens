import { createFileRoute, redirect } from '@tanstack/react-router'
import { fetchSetupStatus } from '@/api'
import { SignUp } from '@/features/auth/sign-up'

export const Route = createFileRoute('/(auth)/sign-up')({
  beforeLoad: async () => {
    const status = await fetchSetupStatus()
    if (status.initialized) throw redirect({ to: '/sign-in' })
  },
  component: SignUp,
})
