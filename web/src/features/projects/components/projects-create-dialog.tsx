import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { fetchCreateProject } from '@/api'
import { AlertCircle } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterProjectMutation } from '@/lib/query/query-invalidation'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useProxyOptions } from '../query'
import {
  PLATFORM_DEFAULT_PROXY_VALUE,
  proxyBackendValue,
  splitScopeText,
} from '../utils'

const createProjectSchema = z.object({
  name: z.string().trim().min(1, '请输入项目名称'),
  group: z.string().trim().max(120, '集团名称过长'),
  proxyId: z.string(),
  scope: z.string(),
})

type CreateProjectForm = z.infer<typeof createProjectSchema>

type ProjectsCreateDialogProps = {
  /** 由父组件条件渲染（打开时才挂载），关闭回调 */
  onOpenChange: (open: boolean) => void
}

export function ProjectsCreateDialog({
  onOpenChange,
}: ProjectsCreateDialogProps) {
  const queryClient = useQueryClient()
  const { options: proxyOptions, isLoading: proxiesLoading } = useProxyOptions()

  const form = useForm<CreateProjectForm>({
    resolver: zodResolver(createProjectSchema),
    defaultValues: {
      name: '',
      group: '',
      proxyId: PLATFORM_DEFAULT_PROXY_VALUE,
      scope: '',
    },
  })

  const createMutation = useMutation({
    mutationFn: (values: CreateProjectForm) =>
      fetchCreateProject({
        name: values.name.trim(),
        group: values.group.trim() || undefined,
        ...splitScopeText(values.scope),
        egress_policy: {
          proxy_id: proxyBackendValue(values.proxyId),
          deny_private: true,
          deny_metadata: true,
        },
      }),
    onSuccess: async () => {
      await invalidateAfterProjectMutation(queryClient)
      toast.success('项目已创建')
      onOpenChange(false)
    },
    onError: (error) => {
      toast.error(getErrorMessage(error, '创建项目失败'))
    },
  })

  const onSubmit = form.handleSubmit((values) => createMutation.mutate(values))

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>新建项目</DialogTitle>
          <DialogDescription>
            项目按业务边界组织扫描目标、范围约束与出站策略。
          </DialogDescription>
        </DialogHeader>
        <Form {...form}>
          <form
            onSubmit={(event) => {
              void onSubmit(event)
            }}
            className='flex flex-col gap-4'
          >
            {createMutation.error ? (
              <Alert variant='destructive' role='alert'>
                <AlertCircle className='size-4' />
                <AlertDescription>
                  {getErrorMessage(createMutation.error, '创建项目失败')}
                </AlertDescription>
              </Alert>
            ) : null}
            <FormField
              control={form.control}
              name='name'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>项目名称</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      placeholder='例如：某集团外部暴露面'
                      aria-label='项目名称'
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='group'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>所属集团（可选）</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      placeholder='集团名称'
                      aria-label='所属集团'
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='proxyId'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>出站代理</FormLabel>
                  <Select
                    value={field.value}
                    onValueChange={field.onChange}
                    disabled={proxiesLoading}
                  >
                    <FormControl>
                      <SelectTrigger className='w-full' aria-label='出站代理'>
                        <SelectValue placeholder='扫描流量经哪个代理出站' />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      {proxyOptions.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Collapsible>
              <CollapsibleTrigger className='text-sm font-medium text-muted-foreground hover:text-foreground'>
                扫描范围约束（可选）
              </CollapsibleTrigger>
              <CollapsibleContent className='mt-2 space-y-2'>
                <p className='text-xs text-muted-foreground'>
                  留空表示不限制目标；设置后，新建任务的目标必须落在该范围内。
                </p>
                <FormField
                  control={form.control}
                  name='scope'
                  render={({ field }) => (
                    <FormItem>
                      <FormControl>
                        <Textarea
                          {...field}
                          rows={4}
                          className='font-mono'
                          placeholder={'example.com\n1.2.3.0/24'}
                          aria-label='扫描范围约束'
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </CollapsibleContent>
            </Collapsible>
            <DialogFooter className='mt-2'>
              <Button
                type='button'
                variant='outline'
                onClick={() => onOpenChange(false)}
              >
                取消
              </Button>
              <Button type='submit' disabled={createMutation.isPending}>
                {createMutation.isPending ? '创建中…' : '创建'}
              </Button>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  )
}
