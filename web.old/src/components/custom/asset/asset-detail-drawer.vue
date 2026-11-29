<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { NTag, NCode, NCollapse, NCollapseItem, NDescriptions, NDescriptionsItem } from 'naive-ui';
import AiJsPanel from './ai-js-panel.vue';
import { formatFromNow } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';
import { SEVERITY_STYLE } from './catalog';
import { DRAWER_WIDTH, MODAL_WIDTH } from '@/constants/ui';
import { fetchICP, fetchAssetScreenshot, fetchCaptureScreenshot, fetchCreateFalsePositive, fetchUpdateAssetTags } from '@/service/api';
import { safeHttpUrl } from '@/utils/url';
import { useCapabilities } from '@/composables/useCapabilities';

const { canWrite } = useCapabilities();
const props = defineProps<{
  show: boolean;
  asset: Api.Asset.Asset | null;
}>();
const emit = defineEmits<{ (e: 'update:show', v: boolean): void; (e: 'updated'): void }>();
const screenshotURL = ref('');
const capturingScreenshot = ref(false);

/** url / webapp 资产才有 JS 可抓，才提供 AI API 发现。 */
const isWebTarget = computed(() => {
  const type = props.asset?.type;
  return type === 'url' || type === 'webapp';
});

// ---------------------------------------------------------------------------
// 标签治理（待测试 / 入口 / 自定义），对齐 ARL 的 add_tag/delete_tag
// ---------------------------------------------------------------------------
const editingTags = ref<string[]>([]);
const savingTags = ref(false);

// ---------------------------------------------------------------------------
// ICP 备案（工信部）
// ---------------------------------------------------------------------------
const icpLoading = ref(false);
const icpError = ref('');
const icpResult = ref<Api.Enrich.ICPResult | null>(null);
const canICP = computed(
  () => ['domain', 'subdomain', 'webapp', 'url'].includes(props.asset?.type ?? '')
);
const icpDomain = computed(() => {
  const raw = (props.asset?.value ?? '').trim();
  const match = raw.match(/^(?:[a-z]+:\/\/)?([^/:?#]+)/i);
  return (match?.[1] ?? '').replace(/\.$/, '');
});
const icpRecords = computed(() => icpResult.value?.records ?? []);

function resetICP() {
  icpResult.value = null;
  icpError.value = '';
  icpLoading.value = false;
}

function icpErrorMessage(err: unknown) {
  const e = err as {
    response?: { data?: { error?: string; detail?: string; retry_after_seconds?: number } };
    msg?: string;
    message?: string;
  } | null;
  const data = e?.response?.data;
  if (data?.retry_after_seconds) {
    return `工信部接口限流，请 ${Math.ceil(data.retry_after_seconds)} 秒后重试`;
  }
  return data?.error || e?.msg || e?.message || 'ICP 查询失败';
}

async function loadICP() {
  if (!canICP.value || !icpDomain.value || icpLoading.value) return;
  icpLoading.value = true;
  icpError.value = '';
  const { data, error } = await fetchICP(icpDomain.value);
  icpLoading.value = false;
  if (error) {
    icpError.value = icpErrorMessage(error);
    return;
  }
  icpResult.value = data ?? null;
}

watch(
  () => props.asset?.id,
  () => {
    editingTags.value = [...(props.asset?.tags ?? [])];
    if (screenshotURL.value) URL.revokeObjectURL(screenshotURL.value);
    screenshotURL.value = '';
    resetICP();
    void loadExistingScreenshot();
  },
  { immediate: true }
);
const tagOptions = computed(() => {
  const presets = ['待测试', '入口', '高价值'];
  return [...new Set([...presets, ...editingTags.value])].map(t => ({ label: t, value: t }));
});
async function saveTags() {
  if (!props.asset) return;
  const before = new Set(props.asset.tags ?? []);
  const after = new Set(editingTags.value);
  const add = [...after].filter(t => !before.has(t));
  const remove = [...before].filter(t => !after.has(t));
  if (!add.length && !remove.length) return;
  savingTags.value = true;
  const { error } = await fetchUpdateAssetTags(props.asset.id, add, remove);
  savingTags.value = false;
  if (error) {
    window.$message?.error('标签保存失败');
    return;
  }
  window.$message?.success('标签已保存');
  emit('updated');
}

const visible = computed({
  get: () => props.show,
  set: v => emit('update:show', v)
});

const isVuln = computed(() => props.asset?.type === 'vulnerability');
const canScreenshot = computed(() =>
  !isVuln.value && ['webapp', 'url', 'endpoint', 'domain', 'subdomain', 'service', 'port'].includes(props.asset?.type ?? '')
);
async function captureScreenshot(fullPage: boolean) {
  if (!props.asset) return;
  capturingScreenshot.value = true;
  const { error } = await fetchCaptureScreenshot(props.asset.project_id, props.asset.id, fullPage);
  if (!error) {
    const image = await fetchAssetScreenshot(props.asset.id);
    if (image.data) {
      if (screenshotURL.value) URL.revokeObjectURL(screenshotURL.value);
      screenshotURL.value = URL.createObjectURL(image.data);
    }
  }
  capturingScreenshot.value = false;
}

/** Show a previously captured screenshot without triggering a new capture. */
async function loadExistingScreenshot() {
  if (!props.asset || !canScreenshot.value) return;
  // Capture the asset id at request time so a slow response does not
  // overwrite the screenshot of a different asset after the drawer
  // switches (A/B race).
  const requestedId = props.asset.id;
  const { data, error } = await fetchAssetScreenshot(requestedId);
  if (error || !data) return;
  // Stale response: the drawer has moved to a different asset.
  if (props.asset?.id !== requestedId) return;
  if (screenshotURL.value) URL.revokeObjectURL(screenshotURL.value);
  screenshotURL.value = URL.createObjectURL(data);
}
const references = computed(() => {
  const r = props.asset?.attrs?.reference;
  return Array.isArray(r)
    ? (r as string[]).map(label => ({ label, href: safeHttpUrl(label) }))
    : [];
});
const templateUrl = computed(() => safeHttpUrl(props.asset?.attrs?.template_url));
const tags = computed(() => {
  const t = props.asset?.attrs?.tags;
  return Array.isArray(t) ? (t as string[]) : [];
});

const suppressVisible = ref(false);
const suppressing = ref(false);
const suppressForm = reactive({ target: '', matcher: '', reason: '' });
function openSuppress() {
  if (!props.asset) return;
  suppressForm.target = String(props.asset.attrs?.matched_url ?? props.asset.value.split('@').slice(1).join('@') ?? '');
  suppressForm.matcher = String(props.asset.attrs?.matcher ?? '');
  suppressForm.reason = '';
  suppressVisible.value = true;
}
async function suppressFinding() {
  if (!props.asset) return;
  suppressing.value = true;
  const { error } = await fetchCreateFalsePositive({
    project_id: props.asset.project_id,
    template_id: String(props.asset.attrs?.template_id ?? props.asset.value.split('@')[0]),
    target: suppressForm.target,
    matcher: suppressForm.matcher,
    reason: suppressForm.reason
  });
  suppressing.value = false;
  if (error) return;
  suppressVisible.value = false;
  visible.value = false;
  window.$message?.success('已加入误报黑名单');
  emit('updated');
}

async function copyCurl() {
  const curl = props.asset?.attrs?.curl;
  if (!curl) return;
  const ok = await copyToClipboard(String(curl));
  if (ok) window.$message?.success('复现命令已复制');
}
</script>

<template>
  <NDrawer v-model:show="visible" :width="DRAWER_WIDTH.detail" placement="right">
    <NDrawerContent v-if="asset" :title="isVuln ? '漏洞详情' : '资产详情'" closable>
      <template v-if="isVuln">
        <div class="flex-col gap-16px">
          <div class="flex-y-center justify-between gap-12px">
            <div class="text-lg font-600">{{ asset.attrs?.name ?? asset.value }}</div>
            <NButton v-if="canWrite" size="small" @click="openSuppress">标记误报</NButton>
          </div>

          <div class="flex items-center gap-8px flex-wrap">
            <NTag
              v-if="asset.attrs?.severity"
              :type="SEVERITY_STYLE[String(asset.attrs.severity).toLowerCase()]?.type ?? 'default'"
              size="small"
              :bordered="false"
              round
            >
              {{ SEVERITY_STYLE[String(asset.attrs.severity).toLowerCase()]?.label ?? asset.attrs.severity }}
            </NTag>
            <span v-if="asset.attrs?.cvss" class="font-mono text-sm">CVSS {{ asset.attrs.cvss }}</span>
            <span v-if="asset.attrs?.cve" class="font-mono text-sm text-error">{{ asset.attrs.cve }}</span>
            <span v-if="asset.attrs?.cwe" class="font-mono text-xs text-secondary">{{ asset.attrs.cwe }}</span>
          </div>

          <div v-if="asset.attrs?.description" class="text-sm leading-relaxed text-secondary whitespace-pre-wrap">
            {{ asset.attrs.description }}
          </div>

          <div v-if="asset.attrs?.matched_url">
            <div class="text-sm font-600 mb-6px">触发 URL</div>
            <div class="font-mono text-sm bg-[var(--xl-inset)] rounded px-2 py-1 break-all">{{ asset.attrs.matched_url }}</div>
          </div>

          <div v-if="asset.attrs?.curl">
            <div class="text-sm font-600 mb-6px">复现命令</div>
            <div class="flex gap-8px items-start">
              <div class="max-h-200px flex-1 overflow-y-auto font-mono text-xs bg-[var(--xl-inset)] rounded px-2 py-1 break-all">{{ asset.attrs.curl }}</div>
              <NButton size="tiny" @click="copyCurl">复制</NButton>
            </div>
          </div>

          <NCollapse v-if="asset.attrs?.request || asset.attrs?.response">
            <NCollapseItem v-if="asset.attrs?.request" title="请求" name="request">
              <div class="max-h-360px overflow-y-auto">
                <NCode :code="String(asset.attrs.request)" language="http" word-wrap />
              </div>
            </NCollapseItem>
            <NCollapseItem v-if="asset.attrs?.response" title="响应" name="response">
              <div class="max-h-360px overflow-y-auto">
                <NCode :code="String(asset.attrs.response)" language="http" word-wrap />
              </div>
            </NCollapseItem>
          </NCollapse>

          <div v-if="references.length">
            <div class="text-sm font-600 mb-6px">参考链接</div>
            <div class="flex-col gap-4px">
              <template v-for="(reference, i) in references" :key="i">
                <a v-if="reference.href" :href="reference.href" target="_blank" rel="noopener noreferrer" class="text-sm text-primary break-all hover:underline">
                  {{ reference.label }}
                </a>
                <span v-else class="text-sm text-secondary break-all">{{ reference.label }}</span>
              </template>
            </div>
          </div>

          <div v-if="asset.attrs?.template_url">
            <a v-if="templateUrl" :href="templateUrl" target="_blank" rel="noopener noreferrer" class="text-sm text-primary hover:underline">
              查看模板源码 →
            </a>
            <span v-else class="text-sm text-secondary break-all">{{ String(asset.attrs.template_url) }}</span>
          </div>

          <div v-if="tags.length">
            <div class="text-sm font-600 mb-6px">标签</div>
            <div class="flex flex-wrap gap-4px">
              <NTag v-for="(t, i) in tags" :key="i" size="small" :bordered="false">{{ t }}</NTag>
            </div>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="flex-col gap-12px">
          <div class="flex-y-center justify-between gap-12px">
            <div class="text-lg font-600 font-mono break-all">{{ asset.value }}</div>
            <NDropdown
              v-if="canWrite && canScreenshot"
              trigger="click"
              :options="[{ label: '截取视口', key: 'viewport' }, { label: '完整页面', key: 'full' }]"
              @select="key => captureScreenshot(key === 'full')"
            >
              <NButton size="small" type="primary" :loading="capturingScreenshot">截图</NButton>
            </NDropdown>
          </div>
          <NImage v-if="screenshotURL" :src="screenshotURL" :img-props="{ style: 'width:100%;border-radius:6px;border:1px solid var(--n-border-color)' }" />
          <AiJsPanel v-if="isWebTarget" :asset="asset" />
          <div v-if="canICP">
            <div class="flex-y-center justify-between mb-6px">
              <span class="text-sm font-600">ICP 备案</span>
              <NButton size="tiny" text :loading="icpLoading" @click="loadICP">
                {{ icpResult || icpError ? '刷新' : '查询备案' }}
              </NButton>
            </div>
            <div v-if="icpLoading" class="flex-y-center gap-8px text-sm text-secondary">
              <NSpin size="small" :stroke-width="14" />
              查询中…
            </div>
            <div v-else-if="icpError" class="text-sm text-error">{{ icpError }}</div>
            <NDescriptions v-else-if="icpRecords.length" :column="1" label-placement="left" size="small" bordered>
              <NDescriptionsItem v-for="(r, i) in icpRecords" :key="i" :label="r.domain || `记录 ${i + 1}`">
                <div class="flex-col gap-2px">
                  <span v-if="r.service_licence" class="font-mono text-xs">{{ r.service_licence }}</span>
                  <span v-if="r.unit_name" class="text-sm">{{ r.unit_name }}</span>
                  <span class="text-xs text-secondary">
                    {{ [r.nature_name, r.main_licence, r.update_record_time].filter(Boolean).join(' · ') }}
                  </span>
                </div>
              </NDescriptionsItem>
            </NDescriptions>
            <div v-else-if="icpResult" class="text-sm text-secondary">未查询到备案信息</div>
            <div v-else class="text-sm text-secondary">未查询，点击右上角「查询备案」</div>
          </div>
          <NDescriptions :column="1" label-placement="left" size="small" bordered>
            <NDescriptionsItem label="类型">{{ asset.type }}</NDescriptionsItem>
            <NDescriptionsItem label="来源">{{ asset.source ?? '—' }}</NDescriptionsItem>
            <NDescriptionsItem label="首次发现">{{ formatFromNow(asset.first_seen) }}</NDescriptionsItem>
            <NDescriptionsItem label="最近发现">{{ formatFromNow(asset.last_seen) }}</NDescriptionsItem>
          </NDescriptions>
          <div v-if="asset.attrs && Object.keys(asset.attrs).length">
            <div class="text-sm font-600 mb-8px">属性</div>
            <NDescriptions :column="1" label-placement="left" size="small" bordered>
              <NDescriptionsItem v-for="(v, k) in asset.attrs" :key="k" :label="String(k)">
                <span class="font-mono text-sm break-all">{{ Array.isArray(v) ? (v as string[]).join(', ') : String(v) }}</span>
              </NDescriptionsItem>
            </NDescriptions>
          </div>
          <div>
            <div class="text-sm font-600 mb-6px">标签</div>
            <div v-if="canWrite" class="flex gap-8px items-start">
              <NSelect v-model:value="editingTags" :options="tagOptions" multiple filterable tag size="small" placeholder="待测试 / 入口 / 自定义" class="flex-1" />
              <NButton size="small" type="primary" :loading="savingTags" @click="saveTags">保存</NButton>
            </div>
            <div v-else class="flex flex-wrap gap-4px">
              <NTag v-for="tag in editingTags" :key="tag" size="small" :bordered="false">{{ tag }}</NTag>
              <span v-if="!editingTags.length" class="text-sm text-secondary">—</span>
            </div>
          </div>
        </div>
      </template>
    </NDrawerContent>
    <NModal v-if="canWrite" v-model:show="suppressVisible" preset="card" title="加入误报黑名单" :style="{ width: `${MODAL_WIDTH.form}px`, maxWidth: 'calc(100vw - 40px)' }" :bordered="false">
      <NForm label-placement="top" :show-feedback="false">
        <NFormItem label="目标匹配">
          <NInput v-model:value="suppressForm.target" class="font-mono" />
        </NFormItem>
        <NFormItem label="Matcher"><NInput v-model:value="suppressForm.matcher" class="font-mono" /></NFormItem>
        <NFormItem label="误报原因"><NInput v-model:value="suppressForm.reason" type="textarea" :rows="3" /></NFormItem>
      </NForm>
      <template #footer>
        <div class="flex justify-end gap-8px">
          <NButton @click="suppressVisible = false">取消</NButton>
          <NButton type="primary" :loading="suppressing" @click="suppressFinding">确认</NButton>
        </div>
      </template>
    </NModal>
  </NDrawer>
</template>
