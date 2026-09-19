#!/usr/bin/env bash
set -euo pipefail

# XLens 演示脚本：一键 passive_recon（scanme.sh）+ 资产导出
# 用法: ./demo/run.sh [域名]   需要网络（被动源 + DNS）

DOMAIN="${1:-scanme.sh}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT_DIR="$(mktemp -d)"
TOKEN="${XLENS_TOKEN:-change-me}"
PORT="${XLENS_PORT:-18099}"

cd "$ROOT"
export PATH="$HOME/go/bin:$HOME/tools/go/bin:$PATH"

echo "[1/5] 构建 xlens"
go build -mod=vendor -o "$OUT_DIR/xlens" ./cmd/xlens

echo "[2/5] 启动 xlens (mem 模式, :$PORT)"
cat >"$OUT_DIR/xlens.yaml" <<YAML
listen: "127.0.0.1:$PORT"
token: "$TOKEN"
log:
  level: "info"
  format: "text"
YAML
"$OUT_DIR/xlens" serve --mem --config "$OUT_DIR/xlens.yaml" >"$OUT_DIR/serve.log" 2>&1 &
SERVER_PID=$!
trap 'kill $SERVER_PID 2>/dev/null || true' EXIT

for i in $(seq 1 20); do
  if curl -sf -H "Authorization: Bearer $TOKEN" "http://127.0.0.1:$PORT/api/v1/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done

AUTH="Authorization: Bearer $TOKEN"
BASE="http://127.0.0.1:$PORT/api/v1"

echo "[3/5] 创建项目 (scope: $DOMAIN)"
PROJECT_ID=$(curl -sf -X POST -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"name\":\"demo-$DOMAIN\",\"scope_domains\":[\"$DOMAIN\"]}" \
  "$BASE/projects" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')

echo "[4/5] 提交 passive_recon 任务 (project=$PROJECT_ID)"
TASK=$(curl -sf -X POST -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"project_id\":\"$PROJECT_ID\",\"recipe\":\"passive_recon\",\"params\":{\"domain\":\"$DOMAIN\"},\"wait_sec\":300}" \
  "$BASE/tasks")
TASK_ID=$(echo "$TASK" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
echo "      task=$TASK_ID"
echo "$TASK" | python3 -c '
import sys, json
t = json.load(sys.stdin)
print("      status=%s jobs=%d/%d findings=%d partial_ok=%s" % (
    t["status"], t["progress"]["done_jobs"], t["progress"]["total_jobs"], t["progress"]["findings"], t["partial_ok"]))'

echo "[5/5] 导出资产图谱 -> $OUT_DIR/assets.json"
curl -sf -H "$AUTH" "$BASE/assets?project_id=$PROJECT_ID&limit=1000" -o "$OUT_DIR/assets_raw.json"
python3 - "$OUT_DIR/assets_raw.json" "$OUT_DIR/assets.json" <<'PYEOF'
import sys, json, collections
with open(sys.argv[1]) as f:
    data = json.load(f)
assets = data["assets"]
by_type = collections.Counter(a["type"] for a in assets)
out = {"total": len(assets), "by_type": dict(by_type), "assets": assets}
with open(sys.argv[2], "w") as f:
    json.dump(out, f, ensure_ascii=False, indent=2)
print("      total=%d %s" % (len(assets), dict(by_type)))
print("      已写入", sys.argv[2])
PYEOF

kill $SERVER_PID 2>/dev/null || true
echo "完成。日志: $OUT_DIR/serve.log"
