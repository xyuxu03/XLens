import { Link } from '@tanstack/react-router'
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { AuthLayout } from '../auth-layout'
import { SignUpForm } from './components/sign-up-form'

export function SignUp() {
  return (
    <AuthLayout>
      <Card className='w-full gap-4 sm:w-sm'>
        <CardHeader>
          <CardTitle className='text-lg tracking-tight'>
            <h1>初始化 XLens</h1>
          </CardTitle>
          <CardDescription>
            注册首个控制台账号。该账号将成为系统管理员，初始化完成后开放注册会自动关闭。
          </CardDescription>
        </CardHeader>
        <CardContent>
          <SignUpForm />
        </CardContent>
        <CardFooter className='justify-center text-sm text-muted-foreground'>
          已完成初始化？
          <Link to='/sign-in' className='ms-1 underline underline-offset-4'>
            返回登录
          </Link>
        </CardFooter>
      </Card>
    </AuthLayout>
  )
}
