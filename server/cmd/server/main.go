package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // Asia/Shanghai must resolve on hosts without a zoneinfo database

	"qr-task2/internal/api"
	"qr-task2/internal/config"
	"qr-task2/internal/scheduler"
	"qr-task2/internal/service"
	"qr-task2/internal/store"
	"qr-task2/internal/ws"
)

func main() {
	// ── Logger ──
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	// ── Config ──
	cfgPath := "config.yaml"
	if v := os.Getenv("CONFIG_PATH"); v != "" {
		cfgPath = v
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}
	slog.Info("config loaded", "listen", cfg.Listen)

	// ── Database ──
	ctx := context.Background()
	db, err := store.New(ctx, cfg.DB)
	if err != nil {
		slog.Error("connect db", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		slog.Error("migrate", "err", err)
		os.Exit(1)
	}
	slog.Info("database ready")

	// ── Services ──
	auth := &service.AuthService{
		Secret:            cfg.JWT.Secret,
		ExpireHours:       cfg.JWT.ExpireHours,
		ClientExpireHours: cfg.JWT.ClientExpireHours,
	}
	appCfg := service.NewAppConfig(cfg.Defaults, cfg.Parser.Proxies...)
	if err := appCfg.Load(ctx, db); err != nil {
		slog.Error("load settings", "err", err)
		os.Exit(1)
	}
	taskSvc := &service.TaskService{Store: db, Cfg: appCfg}

	// No phone is connected to a freshly started process.
	if err := db.MarkAllDevicesOffline(ctx); err != nil {
		slog.Error("reset device status", "err", err)
	}

	// ── WebSocket Hub ──
	hub := ws.NewHub()

	// ── Dispatcher ──
	dispatcher := &service.Dispatcher{
		Store:    db,
		PushFunc: hub.Push,
		Cfg:      appCfg,
	}
	taskSvc.Wake = dispatcher.Wake

	// ── API Handlers ──
	adminH := &api.AdminHandler{Store: db, Auth: auth, TaskSvc: taskSvc, Cfg: appCfg, Hub: hub}
	clientH := &api.ClientHandler{Store: db, Auth: auth, TaskSvc: taskSvc, Cfg: appCfg}
	deviceH := &api.DeviceHandler{Store: db, Auth: auth, Hub: hub, TaskSvc: taskSvc, Cfg: appCfg}
	deviceH.SetupHubCallbacks()

	// ── Router ──
	router := api.SetupRouter(adminH, clientH, deviceH, auth)

	// ── Scheduler ──
	schedCtx, schedCancel := context.WithCancel(ctx)
	sched := &scheduler.Scheduler{
		Store:      db,
		Dispatcher: dispatcher,
		Cfg:        appCfg,
	}
	taskSvc.OnVerifying = sched.NotifyVerifying
	sched.Start(schedCtx)

	// ── Start server ──
	go func() {
		slog.Info("server starting", "addr", cfg.Listen)
		if err := router.Run(cfg.Listen); err != nil {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	// ── Graceful shutdown ──
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("shutting down...")
	schedCancel()
	time.Sleep(500 * time.Millisecond) // let background tasks finish
	slog.Info("bye")
}
