/**
 * 项目范围的文本解析：自由输入（每行一条 / 逗号分隔）拆成后端的
 * domain 与 CIDR 两个桶。CIDR 或裸 IPv4 归 CIDR，其余按域名处理
 * （域名合法性由后端校验）。
 */
export function splitScopeText(text: string) {
  const domains: string[] = [];
  const cidrs: string[] = [];
  for (const raw of text.split(/[\n,]/)) {
    const s = raw.trim();
    if (!s) continue;
    if (s.includes('/') || /^(\d{1,3}\.){3}\d{1,3}$/.test(s)) cidrs.push(s);
    else domains.push(s);
  }
  return { scope_domains: domains, scope_cidrs: cidrs };
}

/** 项目的全部范围条目（域名 + CIDR 合并，保持各自顺序） */
export function projectScopeList(p: Pick<Api.Project.Project, 'scope_domains' | 'scope_cidrs'>) {
  return [...(p.scope_domains ?? []), ...(p.scope_cidrs ?? [])];
}
