package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/castai/omni-blobfuse-mounter/internal/config"
)

func main() {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("config invalid: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// TODO(TDD): wire blobfuse.NewBlobfuseMounter, k8s.NewKubePVManager,
	// k8s.NewKubePVCManager, lifecycle.NewManager and call manager.Start(ctx).
	_ = cfg
	<-ctx.Done()
}
