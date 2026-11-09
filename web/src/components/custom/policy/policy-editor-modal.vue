<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { fetchCreateCustomPolicy, fetchUpdateCustomPolicy } from '@/service/api';
import ExecutionFields from './execution-fields.vue';
import { buildScanPolicy, createPolicyForm, parseScanPolicy } from './model';

const props = defineProps<{
  show: boolean;
  projectId: string;
  projectName?: string;
  policy?: Api.Policy.CustomPolicy | null;
}>();

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void;
  (event: 'saved', policy: Api.Policy.CustomPolicy): void;
}>();

const visible = computed({
  get: () => props.show,
  set: value => emit('update:show', value)
});
const form = ref(createPolicyForm());
const sourceSpec = ref<Api.Policy.ScanPolicy>({});
const mode = ref<'form' | 'json'>('form');
const activeTab = ref('domain');
const jsonText = ref('{}');
const advancedPlaceholder = '{ "capability": { "port": { "ports": "80,443" } } }';
const jsonError = ref('');
const saving = ref(false);

const presetOptions: { label: string; value: Api.Policy.BasePolicyPreset }[] = [
  { label: 'stealth · 低速低并发', value: 'stealth' },
  { label: 'normal · 均衡', value: 'normal' },
  { label: 'aggressive · 高速高并发', value: 'aggressive' },
  { label: 'custom · 仅平台默认值', value: 'custom' }
];
const severityOptions = ['critical', 'high', 'medium', 'low', 'info'].map(value => ({ label: value, value }));
const portModeOptions = [
  { label: '继承', value: '' },
  { label: 'connect', value: 'connect' },
  { label: 'syn', value: 'syn' }
];
const scopeOptions = [
  { label: '继承', value: '' },
  { label: 'strict · 严格限定范围', value: 'strict' },
  { label: 'detect · 检测并记录', value: 'detect' }
];
const pauseOptions = [
  { label: '继承', value: '' },
  { label: 'drain', value: 'drain' },
  { label: 'graceful', value: 'graceful' }
];

watch(
  () => props.show,
  show => {
    if (!show) return;
    const spec = props.policy?.spec ?? {};
    sourceSpec.value = JSON.parse(JSON.stringify(spec)) as Api.Policy.ScanPolicy;
    form.value = createPolicyForm(spec);
    form.value.name = props.policy?.name ?? '';
    form.value.preset = props.policy?.preset ?? 'normal';
    mode.value = 'form';
    activeTab.value = 'domain';
    jsonText.value = JSON.stringify(spec, null, 2);
    jsonError.value = '';
  },
  { immediate: true }
);

function changeMode(next: 'form' | 'json') {
  if (next === mode.value) return;
  jsonError.value = '';
  try {
    if (next === 'json') {
      jsonText.value = JSON.stringify(buildScanPolicy(form.value, sourceSpec.value), null, 2);
      mode.value = next;
      return;
    }
    const parsed = parseScanPolicy(jsonText.value);
    const name = form.value.name;
    const preset = form.value.preset;
    sourceSpec.value = parsed;
    form.value = createPolicyForm(parsed);
    form.value.name = name;
    form.value.preset = preset;
    mode.value = next;
  } catch (error) {
    jsonError.value = (error as Error).message;
  }
}

async function save() {
  if (!props.projectId || !form.value.name.trim()) return;
  saving.value = true;
  jsonError.value = '';
  try {
    const spec =
      mode.value === 'json' ? parseScanPolicy(jsonText.value) : buildScanPolicy(form.value, sourceSpec.value);
    const data: Api.Policy.CustomPolicyRequest = {
      project_id: props.projectId,
      name: form.value.name.trim(),
      preset: form.value.preset,
      spec
    };
    const response = props.policy
      ? await fetchUpdateCustomPolicy(props.policy.id, data)
      : await fetchCreateCustomPolicy(data);
    if (response.error || !response.data) return;
    window.$message?.success(props.policy ? '策略已更新' : '策略已创建');
    emit('saved', response.data);
    visible.value = false;
  } catch (error) {
    jsonError.value = (error as Error).message;
    if (mode.value === 'form') window.$message?.error(jsonError.value);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <NModal
    v-model:show="visible"
    preset="card"
    :title="policy ? `编辑策略 · ${policy.name}` : '新建自定义策略'"
    :bordered="false"
    :mask-closable="false"
    style="width: min(1040px, calc(100vw - 32px))"
    content-style="max-height: calc(100vh - 190px); overflow-y: auto"
  >
    <NForm label-placement="top" size="small" :show-feedback="false">
      <NGrid cols="1 m:3" :x-gap="12" responsive="screen">
        <NGi>
          <NFormItem label="策略名称" required>
            <NInput v-model:value="form.name" maxlength="80" placeholder="例如：生产环境低速 Web 策略" />
          </NFormItem>
        </NGi>
        <NGi>
          <NFormItem label="基础 Preset">
            <NSelect v-model:value="form.preset" :options="presetOptions" />
          </NFormItem>
        </NGi>
        <NGi>
          <NFormItem label="编辑模式">
            <NRadioGroup :value="mode" size="small" @update:value="changeMode">
              <NRadioButton value="form">可视化</NRadioButton>
              <NRadioButton value="json">高级 JSON</NRadioButton>
            </NRadioGroup>
          </NFormItem>
        </NGi>
      </NGrid>

      <div class="mb-3 text-xs opacity-60">所属项目：{{ projectName || projectId }}</div>

      <template v-if="mode === 'form'">
        <NTabs v-model:value="activeTab" type="line" size="small" animated>
          <NTabPane name="domain" tab="域名配置">
            <NGrid cols="1 m:2" :x-gap="12" responsive="screen">
              <NGi>
                <NFormItem label="被动源 sources">
                  <NInput v-model:value="form.capability.subdomain.sources" placeholder="留空继承；逗号分隔" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="排除被动源 exclude_sources">
                  <NInput v-model:value="form.capability.subdomain.exclude_sources" placeholder="逗号分隔" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="DNS resolvers">
                  <NInput v-model:value="form.capability.dns.resolvers" placeholder="例如：1.1.1.1:53, 8.8.8.8:53" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="DNS 查询类型 types">
                  <NInput v-model:value="form.capability.dns.types" placeholder="例如：A, AAAA" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="爆破词表 wordlist">
                  <NInput
                    v-model:value="form.capability.bruteforce.wordlist"
                    placeholder="逗号分隔的爆破词条，例如：www,api,dev"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="爆破词表文件 wordlist_file">
                  <NInput
                    v-model:value="form.capability.bruteforce.wordlist_file"
                    placeholder="服务端受控路径，留空继承"
                  />
                </NFormItem>
              </NGi>
            </NGrid>
            <div class="mb-3 flex flex-wrap gap-x-6 gap-y-2">
              <NCheckbox v-model:checked="form.capability.subdomain.recursive">递归子域枚举</NCheckbox>
              <NCheckbox v-model:checked="form.capability.dns.drop_wildcard">丢弃泛解析</NCheckbox>
              <NCheckbox v-model:checked="form.capability.dns.cdn_check">DNS CDN 检查</NCheckbox>
              <NCheckbox v-model:checked="form.capability.bruteforce.use_massdns">使用 massdns</NCheckbox>
            </div>
            <NGrid cols="1 m:2" :x-gap="12" responsive="screen">
              <NGi>
                <NFormItem label="目标 include（每行一个）">
                  <NInput
                    v-model:value="form.target.include"
                    type="textarea"
                    :rows="3"
                    placeholder="可选；域名、CIDR 或目标表达式"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="目标 exclude（每行一个）">
                  <NInput v-model:value="form.target.exclude" type="textarea" :rows="3" placeholder="可选；排除目标" />
                </NFormItem>
              </NGi>
            </NGrid>
            <NCollapse>
              <NCollapseItem title="域名阶段执行参数" name="execution">
                <div class="mb-2 text-xs opacity-60">子域枚举</div>
                <ExecutionFields v-model="form.execution.subdomain" rate="none" />
                <NDivider class="!my-3" />
                <div class="mb-2 text-xs opacity-60">字典生成</div>
                <ExecutionFields v-model="form.execution.generate" rate="none" />
                <NDivider class="!my-3" />
                <div class="mb-2 text-xs opacity-60">DNS 解析</div>
                <ExecutionFields v-model="form.execution.resolve" rate="qps" />
              </NCollapseItem>
            </NCollapse>
          </NTabPane>

          <NTabPane name="port" tab="端口配置">
            <NGrid cols="1 m:2" :x-gap="12" responsive="screen">
              <NGi>
                <NFormItem label="显式端口 ports">
                  <NInput
                    v-model:value="form.capability.port.ports"
                    placeholder="例如：80,443,8000-8100；优先于 top_ports"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="Top Ports top_ports">
                  <NInput v-model:value="form.capability.port.top_ports" placeholder="例如：top-1000、full；留空继承" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="扫描模式 mode">
                  <NSelect v-model:value="form.capability.port.mode" :options="portModeOptions" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="排除主机 exclude_hosts">
                  <NInput v-model:value="form.capability.port.exclude_hosts" placeholder="IP / CIDR，逗号分隔" />
                </NFormItem>
              </NGi>
            </NGrid>
            <NCollapse>
              <NCollapseItem title="端口扫描执行参数" name="execution">
                <ExecutionFields v-model="form.execution.port_scan" rate="pps" />
              </NCollapseItem>
            </NCollapse>
          </NTabPane>

          <NTabPane name="site" tab="站点配置">
            <NGrid cols="1 m:2" :x-gap="12" responsive="screen">
              <NGi>
                <NFormItem label="HTTP 代理 proxy">
                  <NInput
                    v-model:value="form.capability.http.proxy"
                    placeholder="例如：http://127.0.0.1:8080；留空继承"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="TLS mode">
                  <NInput
                    v-model:value="form.capability.tls.mode"
                    placeholder="留空继承；填写 scanner 支持的 TLS 模式"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="TLS SNI">
                  <NInput v-model:value="form.capability.tls.sni" placeholder="可选 SNI 覆盖" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="爬虫深度 depth">
                  <NInputNumber
                    v-model:value="form.capability.crawl.depth"
                    :min="0"
                    :precision="0"
                    placeholder="继承"
                    clearable
                    class="w-full"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="爬虫速率 rate_limit">
                  <NInputNumber
                    v-model:value="form.capability.crawl.rate_limit"
                    :min="0"
                    :precision="0"
                    placeholder="继承"
                    clearable
                    class="w-full"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="爬虫范围外规则 out_of_scope">
                  <NInput v-model:value="form.capability.crawl.out_of_scope" placeholder="逗号分隔" />
                </NFormItem>
              </NGi>
            </NGrid>
            <div class="mb-3 flex flex-wrap gap-x-6 gap-y-2">
              <NCheckbox v-model:checked="form.capability.http.tech_detect">技术识别</NCheckbox>
              <NCheckbox v-model:checked="form.capability.http.follow_redirects">跟随重定向</NCheckbox>
              <NCheckbox v-model:checked="form.capability.http.cdn_detect">HTTP CDN 检测</NCheckbox>
              <NCheckbox v-model:checked="form.capability.crawl.js_extract">从 JS 提取端点</NCheckbox>
              <NCheckbox v-model:checked="form.capability.crawl.headless">无头浏览器爬取</NCheckbox>
            </div>
            <NGrid cols="1 m:2" :x-gap="12" responsive="screen">
              <NGi>
                <NFormItem label="HTTP 请求头（Key: Value，每行一条）">
                  <NInput
                    v-model:value="form.capability.http.headers"
                    type="textarea"
                    :rows="3"
                    class="font-mono"
                    placeholder="X-Scan-Token: example"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="扫描认证请求头（Key: Value，每行一条）">
                  <NInput
                    v-model:value="form.auth.headers"
                    type="textarea"
                    :rows="3"
                    class="font-mono"
                    placeholder="Authorization: Bearer …"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="扫描认证 Cookie">
                  <NInput
                    v-model:value="form.auth.cookies"
                    type="textarea"
                    :rows="2"
                    class="font-mono"
                    placeholder="session=…; token=…"
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="目标范围 scope_enforcement">
                  <NSelect v-model:value="form.target.scope_enforcement" :options="scopeOptions" />
                </NFormItem>
              </NGi>
            </NGrid>
            <NCollapse class="mb-3">
              <NCollapseItem title="目标与展开预算" name="target">
                <NGrid cols="2 m:4" :x-gap="8" responsive="screen">
                  <NGi>
                    <NFormItem label="目标上限">
                      <NInputNumber
                        v-model:value="form.target.max_targets"
                        :min="0"
                        :precision="0"
                        placeholder="继承"
                        clearable
                        class="w-full"
                      />
                    </NFormItem>
                  </NGi>
                  <NGi>
                    <NFormItem label="展开目标上限">
                      <NInputNumber
                        v-model:value="form.target.max_expanded_targets"
                        :min="0"
                        :precision="0"
                        placeholder="继承"
                        clearable
                        class="w-full"
                      />
                    </NFormItem>
                  </NGi>
                  <NGi>
                    <NFormItem label="展开地址上限">
                      <NInputNumber
                        v-model:value="form.target.max_addresses"
                        :min="0"
                        :precision="0"
                        placeholder="继承"
                        clearable
                        class="w-full"
                      />
                    </NFormItem>
                  </NGi>
                  <NGi>
                    <NFormItem label="展开前缀上限">
                      <NInputNumber
                        v-model:value="form.target.max_prefixes"
                        :min="0"
                        :precision="0"
                        placeholder="继承"
                        clearable
                        class="w-full"
                      />
                    </NFormItem>
                  </NGi>
                </NGrid>
              </NCollapseItem>
              <NCollapseItem title="反馈轮次与生命周期" name="pipeline">
                <NGrid cols="1 m:3" :x-gap="8" responsive="screen">
                  <NGi>
                    <NFormItem label="反馈轮次上限">
                      <NInputNumber
                        v-model:value="form.pipeline.feedback_max_rounds"
                        :min="0"
                        :precision="0"
                        placeholder="继承"
                        clearable
                        class="w-full"
                      />
                    </NFormItem>
                  </NGi>
                  <NGi>
                    <NFormItem label="反馈作业预算">
                      <NInputNumber
                        v-model:value="form.pipeline.feedback_budget"
                        :min="0"
                        :precision="0"
                        placeholder="继承"
                        clearable
                        class="w-full"
                      />
                    </NFormItem>
                  </NGi>
                  <NGi>
                    <NFormItem label="暂停模式">
                      <NSelect v-model:value="form.pipeline.pause_mode" :options="pauseOptions" />
                    </NFormItem>
                  </NGi>
                </NGrid>
              </NCollapseItem>
              <NCollapseItem title="站点阶段执行参数" name="execution">
                <div class="mb-2 text-xs opacity-60">HTTP 探测</div>
                <ExecutionFields v-model="form.execution.http_probe" rate="qps" />
                <NDivider class="!my-3" />
                <div class="mb-2 text-xs opacity-60">TLS 检查</div>
                <ExecutionFields v-model="form.execution.tls_inspect" rate="qps" />
                <NDivider class="!my-3" />
                <div class="mb-2 text-xs opacity-60">爬虫</div>
                <ExecutionFields v-model="form.execution.crawl" rate="qps" />
              </NCollapseItem>
            </NCollapse>
          </NTabPane>

          <NTabPane name="vuln" tab="漏洞配置">
            <NGrid cols="1 m:2" :x-gap="12" responsive="screen">
              <NGi>
                <NFormItem label="Nuclei 模板 tags">
                  <NInput v-model:value="form.capability.vuln.tags" placeholder="例如：cve, exposure, misconfig" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="严重级别 severities">
                  <NSelect
                    v-model:value="form.capability.vuln.severities"
                    :options="severityOptions"
                    multiple
                    placeholder="留空继承，不过滤"
                  />
                </NFormItem>
              </NGi>
            </NGrid>
            <NFormItem label="模板目录 template_dirs（每行一个）">
              <NInput
                v-model:value="form.capability.vuln.template_dirs"
                type="textarea"
                :rows="3"
                class="font-mono"
                placeholder="留空使用平台已配置的 Nuclei 模板目录"
              />
            </NFormItem>
            <NCheckbox v-model:checked="form.capability.capture.enabled" class="mb-3">
              启用流量捕获（仅在包含 traffic_capture 阶段的 Pipeline 中生效）
            </NCheckbox>
            <NCollapse>
              <NCollapseItem title="漏洞扫描执行参数" name="execution">
                <ExecutionFields v-model="form.execution.vuln_scan" rate="qps" />
              </NCollapseItem>
            </NCollapse>
          </NTabPane>
        </NTabs>
      </template>

      <template v-else>
        <NInput
          v-model:value="jsonText"
          type="textarea"
          :rows="24"
          class="font-mono text-12px"
          :placeholder="advancedPlaceholder"
          @update:value="jsonError = ''"
        />
      </template>
      <NAlert v-if="jsonError" type="error" size="small" class="mt-2">{{ jsonError }}</NAlert>
    </NForm>

    <template #footer>
      <div class="flex items-center justify-between">
        <span class="text-xs opacity-60">保存后可在新建任务或定时任务中使用 custom:{{ policy?.id || '策略名称' }}</span>
        <NSpace :size="8">
          <NButton size="small" @click="visible = false">取消</NButton>
          <NButton
            size="small"
            type="primary"
            :loading="saving"
            :disabled="!projectId || !form.name.trim()"
            @click="save"
          >
            保存策略
          </NButton>
        </NSpace>
      </div>
    </template>
  </NModal>
</template>
