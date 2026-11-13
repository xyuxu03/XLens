<script setup lang="ts">
import { computed } from 'vue';
import MarkdownIt from 'markdown-it';
import DOMPurify from 'dompurify';

/**
 * 助手回复的 Markdown 渲染。
 *
 * - html:false — 模型输出里的原始 HTML 一律当纯文本，不参与解析；
 * - DOMPurify 在白名单模式（USE_PROFILES.html）下再清洗一次，
 *   即使渲染器配置被改动，也不会把 <script>/onerror 之类带进 DOM；
 * - 外链强制新窗口并加 rel=noopener，避免通过 window.opener 反向控制控制台。
 */
const props = defineProps<{ content: string }>();

const md = new MarkdownIt({ html: false, linkify: true, breaks: true });

const defaultLinkOpen = md.renderer.rules.link_open;
md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
  const token = tokens[idx];
  token.attrSet('target', '_blank');
  token.attrSet('rel', 'noopener noreferrer nofollow');
  return defaultLinkOpen ? defaultLinkOpen(tokens, idx, options, env, self) : self.renderToken(tokens, idx, options);
};

const html = computed(() => DOMPurify.sanitize(md.render(props.content ?? ''), { USE_PROFILES: { html: true } }));
</script>

<template>
  <!-- 内容已经过 DOMPurify 白名单清洗 -->
  <!-- eslint-disable-next-line vue/no-v-html -->
  <div class="md-content" v-html="html" />
</template>

<style scoped>
.md-content {
  font-size: 14px;
  line-height: 1.72;
  overflow-wrap: anywhere;
}

.md-content :deep(> :first-child) {
  margin-top: 0;
}

.md-content :deep(> :last-child) {
  margin-bottom: 0;
}

.md-content :deep(p) {
  margin: 0.5em 0;
}

.md-content :deep(h1),
.md-content :deep(h2),
.md-content :deep(h3),
.md-content :deep(h4) {
  margin: 1em 0 0.5em;
  font-size: 15px;
  font-weight: 600;
  line-height: 1.4;
}

.md-content :deep(ul),
.md-content :deep(ol) {
  margin: 0.5em 0;
  padding-left: 1.4em;
}

.md-content :deep(li + li) {
  margin-top: 0.2em;
}

.md-content :deep(code) {
  padding: 0.15em 0.35em;
  font-family: ui-monospace, sfmono-regular, 'SF Mono', menlo, monospace;
  font-size: 0.88em;
  background: rgb(var(--base-text-color) / 0.07);
  border-radius: 4px;
}

.md-content :deep(pre) {
  margin: 0.6em 0;
  padding: 10px 12px;
  overflow-x: auto;
  background: rgb(var(--base-text-color) / 0.05);
  border: 1px solid var(--xl-border);
  border-radius: 8px;
}

.md-content :deep(pre code) {
  padding: 0;
  background: transparent;
}

.md-content :deep(blockquote) {
  margin: 0.6em 0;
  padding-left: 12px;
  color: var(--xl-muted);
  border-left: 3px solid var(--xl-border-strong);
}

.md-content :deep(table) {
  margin: 0.6em 0;
  border-collapse: collapse;
  font-size: 13px;
}

.md-content :deep(th),
.md-content :deep(td) {
  padding: 5px 10px;
  border: 1px solid var(--xl-border);
}

.md-content :deep(th) {
  font-weight: 600;
  background: rgb(var(--base-text-color) / 0.04);
}

.md-content :deep(a) {
  color: rgb(var(--primary-color));
  text-decoration: underline;
  text-underline-offset: 2px;
}

.md-content :deep(hr) {
  margin: 1em 0;
  border: 0;
  border-top: 1px solid var(--xl-border);
}
</style>
