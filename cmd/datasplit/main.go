// 机器学习数据集切分审计服务入口。
//
// 用法：
//
//	datasplit --addr :8080 --db datasplit.db   # 启动 HTTP 服务
//	datasplit --smoke-test                     # 确定性端到端自检后退出（Docker 判据）
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"task163-datasplit/internal/httpapi"
	"task163-datasplit/internal/service"
	"task163-datasplit/internal/store"
)

func main() {
	dbPath := flag.String("db", "datasplit.db", "SQLite database path")
	address := flag.String("addr", ":8080", "HTTP listen address")
	smoke := flag.Bool("smoke-test", false, "run deterministic end-to-end self-check and exit")
	flag.Parse()

	if *smoke {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// 自检必须从空库开始：使用临时数据库，保证每次运行确定性一致。
		tmpDB := *dbPath + ".smoke-" + fmt.Sprintf("%d", os.Getpid()) + ".db"
		stSmoke, err := store.Open(tmpDB)
		if err != nil {
			log.Fatalf("smoke open store: %v", err)
		}
		appSmoke := service.New(store.NewRepositories(stSmoke))
		if err := appSmoke.RunDemo(ctx); err != nil {
			stSmoke.Close()
			os.Remove(tmpDB)
			log.Fatalf("smoke test failed: %v", err)
		}
		// 关闭并重开同一数据库，验证持久化与重启恢复。
		if err := stSmoke.Close(); err != nil {
			log.Fatalf("smoke close store: %v", err)
		}
		stReopen, err := store.Open(tmpDB)
		if err != nil {
			log.Fatalf("smoke reopen store: %v", err)
		}
		appReopen := service.New(store.NewRepositories(stReopen))
		datasets, err := appReopen.ListDatasets(ctx)
		if err != nil || len(datasets) == 0 {
			log.Fatalf("smoke restart check failed: datasets=%d err=%v", len(datasets), err)
		}
		ds := datasets[0]
		splits, err := appReopen.ListSplits(ctx, ds.ID)
		if err != nil || len(splits) < 2 {
			log.Fatalf("smoke restart check failed: splits=%d err=%v", len(splits), err)
		}
		// 重启后 open 批次应可被恢复（演示无 open 批次，仅验证 API 不报错）。
		if _, err := appReopen.ResumeBatches(ctx, ds.ID); err != nil {
			log.Fatalf("smoke resume check failed: %v", err)
		}
		report, err := appReopen.SelfCheck(ctx)
		if err != nil || !report.IntegrityOK {
			log.Fatalf("smoke selfcheck failed: %+v err=%v", report, err)
		}
		stReopen.Close()
		os.Remove(tmpDB)
		fmt.Fprintln(os.Stdout, "task163-datasplit smoke test passed")
		return
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	repos := store.NewRepositories(st)
	app := service.New(repos)

	srv := &http.Server{
		Addr:              *address,
		Handler:           httpapi.New(app).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("task163-datasplit listening on %s (db=%s)", *address, *dbPath)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
