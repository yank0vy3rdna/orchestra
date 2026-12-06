package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/agent"
	"github.com/yank0vy3rdna/orchestra/internal/api"
	"github.com/yank0vy3rdna/orchestra/internal/config"
	"github.com/yank0vy3rdna/orchestra/internal/docker"
	"github.com/yank0vy3rdna/orchestra/internal/secret"
	"github.com/yank0vy3rdna/orchestra/internal/store"
	"github.com/yank0vy3rdna/orchestra/internal/telegram"
	"github.com/yank0vy3rdna/orchestra/internal/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.Load()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	box, err := secret.LoadOrCreate(cfg.MasterKey, cfg.DataDir)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir, box)
	if err != nil {
		return err
	}
	defer st.Close()
	rt, err := docker.New()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	hub := agent.NewHub()
	mgr := agent.NewManager(st, rt, hub, cfg.AgentImage, cfg.DataDir, log)
	bot := telegram.NewBot(st, mgr, log)
	mgr.SetNotifier(bot)
	mgr.SetAgentAPI(cfg.AgentAPI)
	docker.SessionNetwork = cfg.SessionNet
	bot.Reload()
	defer bot.Stop()
	go mgr.Run(ctx)

	srv := api.New(cfg, st, mgr, bot, box, web.Handler(), log)
	httpSrv := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 15 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
	}()
	log.Info("orchestra listening", "addr", cfg.Listen, "data", cfg.DataDir, "agent_image", cfg.AgentImage)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
