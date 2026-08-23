package ingest

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

// Importer 负责把样本行写入数据集，并维护批次的幂等与断点状态。
type Importer struct {
	repos *store.Repositories
}

// NewImporter 构造导入器。
func NewImporter(repos *store.Repositories) *Importer {
	return &Importer{repos: repos}
}

// AppendRows 向批次追加一批行。
// 幂等语义：以行为单位按 external_id 判重（同数据集内已存在的样本跳过并记录），
// 批次断点游标推进到已成功落库的行数，超大批次可分多次调用。
func (im *Importer) AppendRows(ctx context.Context, batch *model.ImportBatch, rows []*Row) (*AppendResult, error) {
	if batch.Status != model.BatchOpen {
		return nil, fmt.Errorf("%w: batch %d is %s, only open batches accept rows", model.ErrStateMachine, batch.ID, batch.Status)
	}
	if len(rows) == 0 {
		return &AppendResult{}, nil
	}
	// 锁定批次内容哈希：同批次必须内容一致（幂等防篡改）。
	if batch.ContentHash == "" {
		contentHash := ContentHash(rows)
		if err := im.repos.Batches.SetContentHash(ctx, batch.ID, contentHash); err != nil {
			// 已有哈希且不同 → 冲突；相同则允许继续
			b, err2 := im.repos.Batches.GetBatch(ctx, batch.ID)
			if err2 != nil {
				return nil, err2
			}
			if b.ContentHash != contentHash {
				return nil, fmt.Errorf("%w: batch content hash mismatch", model.ErrConflict)
			}
		} else {
			batch.ContentHash = contentHash
		}
	} else {
		// 重放：内容哈希必须与锁定值一致（断点续传时校验）
		if ContentHash(rows) != batch.ContentHash && !strings.HasPrefix(batch.Source, "resumed") {
			return nil, fmt.Errorf("%w: replay content hash mismatch", model.ErrConflict)
		}
	}

	inserted := 0
	skipped := 0
	for _, r := range rows {
		smp := &model.Sample{
			DatasetID:  batch.DatasetID,
			BatchID:    batch.ID,
			ExternalID: r.ExternalID,
			GroupKey:   r.GroupKey,
			Labels:     r.Labels,
			Features:   r.Features,
			RowHash:    store.HashString(r.Canonical()),
		}
		if _, err := im.repos.Samples.InsertSample(ctx, smp); err != nil {
			if err == model.ErrDuplicate {
				skipped++
				continue
			}
			return nil, err
		}
		inserted++
	}
	// 断点游标按本批实际成功落库的行数推进，避免幂等重放时游标越过已落库行数。
	// 这样返回的续传位置、持久化的 offset_n / row_count 与重新查询到的断点三者一致，
	// 均准确表示该批次已成功落库的行数。
	if err := im.repos.Batches.AdvanceOffset(ctx, batch.ID, int64(inserted)); err != nil {
		return nil, err
	}
	if err := im.repos.Datasets.TouchDataset(ctx, batch.DatasetID); err != nil {
		return nil, err
	}
	// 续传位置 = 当前批次已成功落库的行数（断点游标），
	// 与持久化的 offset_n / row_count 保持一致：客户端从 rows[Offset] 继续发送。
	return &AppendResult{Inserted: inserted, Skipped: skipped, Offset: batch.Offset + int64(inserted)}, nil
}

// AppendResult 追加结果。
type AppendResult struct {
	Inserted int   `json:"inserted"`
	Skipped  int   `json:"skipped"`
	Offset   int64 `json:"offset"`
}

// ContentHash 计算一批行的内容哈希（规范化后按行拼接）。
func ContentHash(rows []*Row) string {
	canon := make([]string, 0, len(rows))
	for _, r := range rows {
		canon = append(canon, r.Canonical())
	}
	sort.Strings(canon)
	return store.HashLines(canon)
}

// CompleteBatch 完成批次：置为 completed 并返回最终统计。
func (im *Importer) CompleteBatch(ctx context.Context, batchID int64) (*model.ImportBatch, error) {
	b, err := im.repos.Batches.GetBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	if b.Status == model.BatchCompleted {
		return b, nil
	}
	if err := im.repos.Batches.CompleteBatch(ctx, batchID); err != nil {
		return nil, err
	}
	return im.repos.Batches.GetBatch(ctx, batchID)
}

// ResumeOpenBatches 重启后恢复：把所有 open 批次重新置为可续传状态并返回列表。
// 断点游标即已落库行数，客户端从 offset 之后继续发送即可。
func (im *Importer) ResumeOpenBatches(ctx context.Context, datasetID int64) ([]*model.ImportBatch, error) {
	batches, err := im.repos.Batches.ListBatches(ctx, datasetID)
	if err != nil {
		return nil, err
	}
	out := make([]*model.ImportBatch, 0)
	for _, b := range batches {
		if b.Status == model.BatchOpen {
			out = append(out, b)
		}
	}
	return out, nil
}

// ReplayBatch 校验批次断点：如果批次已完成但 offset 与落库行数不一致，返回错误。
func (im *Importer) ReplayBatch(ctx context.Context, batchID int64) error {
	b, err := im.repos.Batches.GetBatch(ctx, batchID)
	if err != nil {
		return err
	}
	if b.Status == model.BatchCompleted {
		n, err := im.repos.Samples.CountSamples(ctx, b.DatasetID)
		if err != nil {
			return err
		}
		if n < b.Offset {
			return fmt.Errorf("%w: completed batch %d offset %d exceeds stored samples %d", model.ErrInternal, batchID, b.Offset, n)
		}
	}
	return nil
}
