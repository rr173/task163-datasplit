# task163-datasplit · 机器学习数据集切分审计服务

基于 REQ-20260822-025 生成。算法团队提交样本清单、标签层级和切分策略，服务验证
训练/验证/测试集之间的**泄漏**、**类别偏差**和**分组约束**，并生成可复现切分清单。

## 业务闭环

1. **流式导入**：算法团队创建导入批次并按行提交样本；批次以内容哈希幂等判重，
   重复提交（同批次重放 / 跨批次同 external_id）不会产生重复样本；
   超大批次可在服务重启后通过断点游标（offset）继续。
2. **标签层级**：提交标签树（父/子路径），样本标签可对照树校验与展示。
3. **切分策略**：训练/验证/测试比例、分组键、分层标签、随机种子、最小样本数、
   偏差容忍度；策略版本化，更新即递增版本。
4. **策略试算**：按分组键聚合样本（同组必须同集合），按比例分层分配；
   同一种子重放结果一致（可复现）。
5. **审计**：泄漏检测（重复样本 / 跨集合）、类别偏差（相对全局占比偏移）、
   分组约束违规、覆盖度（min_per_split）。
6. **审计确认**：审计员批准或驳回试算（仅 audited → approved）。
7. **切分发布**：基于已批准试算发布**不可变**切分，固化数据集快照哈希 + 策略哈希
   + 分配快照；样本后续增删改不影响已发布版本（快照隔离），旧 live 版自动置为 superseded。
8. **两版比较**：比较两个发布版本的样本移动、新增、移除与标签迁移。
9. **自检**：DB 完整性（PRAGMA integrity_check）+ 关键表计数。

## 标准命令

```bash
export GO_BIN=$(command -v go)          # go1.26.3, GOTOOLCHAIN=local
CGO_ENABLED=0 GOTOOLCHAIN=local $GO_BIN build ./...
CGO_ENABLED=0 GOTOOLCHAIN=local $GO_BIN vet   ./...
CGO_ENABLED=0 GOTOOLCHAIN=local $GO_BIN test  ./...
$GO_BIN run ./cmd/datasplit --smoke-test       # 离线端到端自检（含 DB 关闭重开恢复验证）

# 长驻服务
$GO_BIN run ./cmd/datasplit --addr=:8080 --db=datasplit.db
```

健康检查 `GET /healthz`；全部业务 API 前缀 `/api`。

## API 一览

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | /api/datasets | 创建数据集 |
| GET | /api/datasets | 列表 |
| GET | /api/datasets/{id} | 详情 |
| POST | /api/datasets/{id}/archive | 归档 |
| POST | /api/datasets/{id}/batches | 创建导入批次 |
| GET | /api/datasets/{id}/batches | 批次列表 |
| POST | /api/datasets/{id}/batches/resume | 重启后恢复 open 批次 |
| GET | /api/batches/{id} | 批次状态（含断点 offset） |
| POST | /api/batches/{id}/rows | 追加样本行（幂等） |
| POST | /api/batches/{id}/complete | 完成批次 |
| PUT | /api/datasets/{id}/labels | 设置标签层级 |
| GET | /api/datasets/{id}/labels | 标签层级 |
| POST | /api/datasets/{id}/policies | 创建切分策略 |
| GET | /api/datasets/{id}/policies | 策略列表 |
| GET | /api/policies/{id} | 策略详情 |
| PUT | /api/policies/{id} | 更新策略（版本+1） |
| POST | /api/policies/{id}/retire | 退休策略 |
| POST | /api/policies/{id}/trials | 策略试算 |
| GET | /api/datasets/{id}/trials | 试算列表 |
| GET | /api/trials/{id} | 试算详情（分配+发现） |
| POST | /api/trials/{id}/approve | 审计确认 |
| POST | /api/trials/{id}/reject | 驳回 |
| POST | /api/splits | 发布切分 |
| GET | /api/datasets/{id}/splits | 发布列表 |
| GET | /api/splits/{id} | 发布详情 |
| GET | /api/splits/{id}/entries | 分配快照 |
| POST | /api/splits/{id}/revoke | 撤销发布 |
| POST | /api/splits/compare | 两版比较 |
| GET | /api/datasets/{id}/audit/findings | 审计台账 |
| GET | /api/audit/events | 审计事件 |
| GET | /api/stats | 统计 |
| POST | /api/selfcheck | 自检 |

## 技术栈

- Go 1.26.3（`GOTOOLCHAIN=local`，`CGO_ENABLED=0`）
- SQLite（纯 Go 驱动 `modernc.org/sqlite`，离线可构建）
- 组件版本锁见 `component-versions.json`
