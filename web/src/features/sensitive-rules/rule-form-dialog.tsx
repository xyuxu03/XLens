import { useState } from 'react'
import { LoaderCircleIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { SEVERITY_LABELS } from '@/components/shared'
import {
  RULE_SEVERITIES,
  parseKeywordsInput,
  ruleToFormValues,
  validateRuleForm,
  type RuleFormIssues,
  type RuleFormValues,
} from './utils'

type Scope = 'project' | 'global'

type RuleFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 编辑中的规则；null = 新建 */
  rule: Api.Sensitive.Rule | null
  /** 当前作用域：global = 全局目录（仅 system_admin 可达），project = 项目 */
  scope: Scope
  projectId: string
  projectOptions: Array<{ label: string; value: string }>
  /** 保存（由父层接 useSensitiveRuleMutations，成功后关窗） */
  onSubmit: (payload: Api.Sensitive.RuleRequestBody, ref?: string) => void
  saving: boolean
}

function emptyValues(): RuleFormValues {
  return {
    id: '',
    name: '',
    pattern: '',
    keywordsText: '',
    severity: 'medium',
    valueGroup: -1,
    description: '',
    enabled: true,
  }
}

/**
 * 创建 / 编辑敏感规则。合法的 scope 由页面权限控制：
 * - 全局目录按钮只在 canManageSystem 的页面显示
 * - 项目内新建/编辑传当前 projectId
 */
export function RuleFormDialog({
  open,
  onOpenChange,
  rule,
  scope,
  projectId,
  projectOptions,
  onSubmit,
  saving,
}: RuleFormDialogProps) {
  const [form, setForm] = useState<RuleFormValues>(() => emptyValues())
  const [shownIssues, setShownIssues] = useState<RuleFormIssues>({})
  const [prevKey, setPrevKey] = useState('')
  const key = `${open}:${rule?.id ?? 'new'}:${scope}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open) {
      setForm(rule ? ruleToFormValues(rule) : emptyValues())
      setShownIssues({})
    }
  }

  function patch(next: Partial<RuleFormValues>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  function save() {
    const issues = validateRuleForm(form)
    setShownIssues(issues)
    if (issues.name || issues.pattern) return
    const payload: Api.Sensitive.RuleRequestBody = {
      project_id: scope === 'project' ? projectId : undefined,
      id: form.id.trim() || undefined,
      name: form.name.trim(),
      pattern: form.pattern,
      keywords: parseKeywordsInput(form.keywordsText),
      severity: form.severity,
      value_group: Number.isFinite(form.valueGroup) ? form.valueGroup : -1,
      description: form.description.trim() || undefined,
      enabled: form.enabled,
    }
    onSubmit(payload, rule?.id)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>
            {rule
              ? '编辑规则'
              : scope === 'global'
                ? '新建全局规则'
                : '新建项目规则'}
          </DialogTitle>
          <DialogDescription>
            规则由平台正则引擎（RE2）执行：正则需匹配到完整 secret，
            关键词用于第一层预筛（无关键词 = 全量扫描）。
            {scope === 'global' ? ' 全局规则对所有项目生效。' : ''}
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          {scope === 'project' && !rule ? (
            <div className='flex flex-col gap-1.5'>
              <Label>所属项目</Label>
              <Select
                value={projectId}
                onValueChange={() => undefined}
                disabled
              >
                <SelectTrigger className='w-full' aria-label='所属项目'>
                  <SelectValue placeholder='选择项目' />
                </SelectTrigger>
                <SelectContent>
                  {(projectOptions.length
                    ? projectOptions
                    : [{ label: projectId, value: projectId }]
                  ).map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      {option.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className='text-xs text-muted-foreground'>
                规则将创建在上方所选项目内
              </p>
            </div>
          ) : null}

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='rule-name'>规则名称</Label>
              <Input
                id='rule-name'
                value={form.name}
                onChange={(event) => patch({ name: event.target.value })}
                aria-invalid={Boolean(shownIssues.name)}
                placeholder='例如：内部 SSO Token'
              />
              {shownIssues.name ? (
                <p className='text-xs text-destructive' role='alert'>
                  {shownIssues.name}
                </p>
              ) : null}
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='rule-severity'>严重度</Label>
              <Select
                value={form.severity}
                onValueChange={(value) => patch({ severity: value })}
              >
                <SelectTrigger id='rule-severity' className='w-full'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {RULE_SEVERITIES.map((severity) => (
                    <SelectItem key={severity} value={severity}>
                      {SEVERITY_LABELS[severity]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='rule-pattern'>匹配正则</Label>
            <Input
              id='rule-pattern'
              className='font-mono text-xs'
              value={form.pattern}
              onChange={(event) => patch({ pattern: event.target.value })}
              aria-invalid={Boolean(shownIssues.pattern)}
              placeholder='(内部SSO-[A-Za-z0-9]{24})'
            />
            {shownIssues.pattern ? (
              <p className='text-xs text-destructive' role='alert'>
                {shownIssues.pattern}
              </p>
            ) : null}
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='rule-keywords'>
                预筛关键词（逗号分隔，可空）
              </Label>
              <Input
                id='rule-keywords'
                className='font-mono text-xs'
                value={form.keywordsText}
                onChange={(event) =>
                  patch({ keywordsText: event.target.value })
                }
                placeholder='sso, token'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='rule-value-group'>捕获组</Label>
              <Input
                id='rule-value-group'
                type='number'
                step={1}
                value={form.valueGroup}
                onChange={(event) =>
                  patch({ valueGroup: Number(event.target.value || 0) })
                }
                aria-describedby='rule-value-group-hint'
              />
              <p
                id='rule-value-group-hint'
                className='text-xs text-muted-foreground'
              >
                0=整行匹配，1=第 1 捕获组，-1=最后一个非空捕获组
              </p>
            </div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='rule-description'>描述（可选）</Label>
            <Textarea
              id='rule-description'
              rows={2}
              value={form.description}
              onChange={(event) => patch({ description: event.target.value })}
              placeholder='一句话说明这条规则检测什么'
            />
          </div>

          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='rule-enabled'>启用规则</Label>
              <p className='text-xs text-muted-foreground'>
                关闭后本作用域不再按此规则扫描
              </p>
            </div>
            <Switch
              id='rule-enabled'
              checked={form.enabled}
              onCheckedChange={(enabled) => patch({ enabled })}
            />
          </div>
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={saving}
          >
            取消
          </Button>
          <Button type='button' onClick={save} disabled={saving}>
            {saving ? (
              <LoaderCircleIcon className='animate-spin' aria-hidden='true' />
            ) : null}
            {rule ? '保存修改' : '创建规则'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
