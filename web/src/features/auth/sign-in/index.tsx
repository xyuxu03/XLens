import { useSearch } from '@tanstack/react-router'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { AuthBrand, AuthLayout } from '../auth-layout'
import { UserAuthForm } from './components/user-auth-form'

export function SignIn() {
  const { redirect } = useSearch({ from: '/(auth)/sign-in' })

  return (
    <AuthLayout>
      <Card>
        <CardHeader>
          <AuthBrand />
        </CardHeader>
        <CardContent>
          <UserAuthForm redirectTo={redirect} />
        </CardContent>
      </Card>
    </AuthLayout>
  )
}
