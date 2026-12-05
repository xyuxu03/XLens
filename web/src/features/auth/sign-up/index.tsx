import { Link } from '@tanstack/react-router'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { AuthBrand, AuthLayout } from '../auth-layout'
import { SignUpForm } from './components/sign-up-form'

export function SignUp() {
  return (
    <AuthLayout>
      <Card>
        <CardHeader>
          <AuthBrand subtitle='注册首个管理员账号，初始化完成后开放注册会自动关闭' />
        </CardHeader>
        <CardContent>
          <SignUpForm />
          <p className='mt-4 text-center text-sm text-muted-foreground'>
            已完成初始化？
            <Link to='/sign-in' className='ms-1 underline underline-offset-4'>
              返回登录
            </Link>
          </p>
        </CardContent>
      </Card>
    </AuthLayout>
  )
}
