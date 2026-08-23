# BENZHI_README · 机器学习数据集切分审计服务（评测说明）

任务号 task163，基于 REQ-20260822-025 生成。纯后端 Go 服务，无前端页面。

## 评测命令

```bash
export GO_BIN=$(command -v go)          # go1.26.3, GOTOOLCHAIN=local
CGO_ENABLED=0 GOTOOLCHAIN=local $GO_BIN build ./...
CGO_ENABLED=0 GOTOOLCHAIN=local $GO_BIN vet   ./...
CGO_ENABLED=0 GOTOOLCHAIN=local $GO_BIN test  ./...
$GO_BIN run ./cmd/datasplit --smoke-test
```

`--smoke-test` 契约（Docker 判据）：

1. 从空临时库开始，创建数据集 → 流式导入（两批 + 幂等重放）→ 标签层级 →
   策略 → 试算 → 审计确认 → 发布 v1；
2. 追加新样本 → 重新试算 → 发布 v2 → 验证 v1 快照不变（不可变切分）；
3. 两版比较 + 自检；
4. **关闭并重新打开同一数据库**，验证持久化与重启恢复（列表/发布/自检）；
5. 以 0 退出码结束。

## HTTP API

全部业务接口前缀 `/api`，健康检查 `GET /healthz`。核心流程示例：

```bash
# 1. 建数据集
curl -s -X POST localhost:8080/api/datasets -d '{"name":"fraud"}'
# 2. 建批次并追加行（JSONL 行集合，幂等）
curl -s -X POST localhost:8080/api/datasets/1/batches -d '{"source":"p1"}'
curl -s -X POST localhost:8080/api/batches/1/rows \
  -d '{"rows":[{"external_id":"a","group_key":"g1","labels":["risk:high"],"features":{"amount":"100"}}]}'
curl -s -X POST localhost:8080/api/batches/1/complete
# 3. 标签层级
curl -s -X PUT localhost:8080/api/datasets/1/labels \
  -d '{"nodes":[{"name":"risk"},{"parent":"risk","name":"high"},{"parent":"risk","name":"low"}]}'
# 4. 策略 + 试算 + 批准 + 发布
curl -s -X POST localhost:8080/api/datasets/1/policies \
  -d '{"name":"8-1-1","train_ratio":0.8,"val_ratio":0.1,"test_ratio":0.1,"group_key":"group","seed":42}'
curl -s -X POST localhost:8080/api/policies/1/trials
curl -s -X POST localhost:8080/api/trials/1/approve -d '{"actor":"auditor","remark":"ok"}'
curl -s -X POST localhost:8080/api/splits -d '{"trial_id":1,"name":"v1"}'
# 5. 两版比较 / 自检
curl -s -X POST localhost:8080/api/splits/compare -d '{"from_id":1,"to_id":2}'
curl -s -X POST localhost:8080/api/selfcheck
```

## Docker 双架构

```bash
bash build_benzhi_docker.sh task163-datasplit linux/amd64
docker run --rm task163-datasplit --smoke-test    # 必须通过

bash build_benzhi_docker.sh task163-datasplit linux/arm64
docker run --rm task163-datasplit --smoke-test    # 必须通过
```

镜像默认 `CMD ["--smoke-test"]`，直接 `docker run --rm <image>` 即执行端到端自检。

## 不可变切分语义

发布切分时固化：数据集快照哈希（全部样本行哈希聚合）+ 策略哈希 + 分配快照
（split_entries）。此后样本的增删改不影响已发布版本；发布新版本时旧 live 版本
自动置为 `superseded`，可撤销（`revoked`）但不可删除或覆盖。
