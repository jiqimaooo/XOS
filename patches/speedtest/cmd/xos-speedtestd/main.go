package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
	"xos-speedtest/internal/scheduler"
	"xos-speedtest/internal/server"
	"xos-speedtest/internal/storage"
	"xos-speedtest/internal/switcher"
	"xos-speedtest/internal/tester"
)

func main() {
	dataDir := flag.String("data", config.DefaultDataDir, "持久化配置与历史数据目录")
	runDir := flag.String("run", config.DefaultRunDir, "运行期沙箱临时目录")
	sockPath := flag.String("sock", config.DefaultSock, "本机 Unix Socket 监听路径")
	flag.Parse()

	log.SetFlags(log.LstdFlags | log.Lshortfile)

	cfgMgr, err := config.NewManager(*dataDir)
	if err != nil {
		log.Fatalf("init config failed: %v", err)
	}
	store, err := storage.NewStore(*dataDir)
	if err != nil {
		log.Fatalf("init storage failed: %v", err)
	}
	ocClient := openclash.NewClient()

	var sched *scheduler.Scheduler
	runner := tester.NewRunner(cfgMgr, ocClient, *runDir, func(snap tester.RunSnapshot) {
		cfg := cfgMgr.Get()
		if err := store.SaveRun(snap, cfg.Defaults.RetentionDays); err != nil {
			log.Printf("save run failed: %v", err)
		}
		if sched != nil {
			sched.OnRunCompleted(snap)
		}
	})

	sched = scheduler.New(cfgMgr, ocClient, runner, store)
	sched.Start()

	sw := switcher.New(*dataDir, cfgMgr, ocClient, runner, store)
	sw.SetRunDir(*runDir)
	sw.Start()

	srv := server.New(*sockPath, cfgMgr, ocClient, runner, store, sched, sw)
	if err := srv.Start(); err != nil {
		log.Fatalf("start unix socket server failed: %v", err)
	}
	log.Printf("xos-speedtestd %s started (sock=%s, data=%s)", server.Version, *sockPath, *dataDir)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Printf("xos-speedtestd shutting down...")
	sw.Stop()
	sched.Stop()
	runner.Stop()
	srv.Close()
}
