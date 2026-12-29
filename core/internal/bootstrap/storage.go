package bootstrap

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"wa-bot/internal/config"
	"wa-bot/internal/platform/objectstorage"
	"wa-bot/internal/platform/storage"
)

// MediaRuntime holds the active object storage provider, staging wrapper, and optional S3 gateway.
type MediaRuntime struct {
	Wrapper    *objectstorage.Wrapper
	Media      *storage.ObjectMediaStorage
	Gateway    *objectstorage.Gateway
	shutdownMu sync.Mutex
	onShutdown []func()
}

// OnShutdown registers a callback to run before process exit on SIGINT/SIGTERM.
func (rt *MediaRuntime) OnShutdown(fn func()) {
	if fn == nil {
		return
	}
	rt.shutdownMu.Lock()
	defer rt.shutdownMu.Unlock()
	rt.onShutdown = append(rt.onShutdown, fn)
}

func SetupObjectStorage() (*MediaRuntime, error) {
	cfg := config.ObjectStorageConfigFromEnv()
	wrapper, err := objectstorage.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("object storage (%s): %w", cfg.Driver, err)
	}
	staging, err := objectstorage.NewStaging(wrapper, config.EnvOr("OBJECT_STORAGE_STAGING_DIR", filepath.Join("tmp", "staging")))
	if err != nil {
		_ = wrapper.Close()
		return nil, err
	}
	rt := &MediaRuntime{Wrapper: wrapper, Media: storage.NewObjectMediaStorage(wrapper, staging)}

	if config.EnvBool("S3_GATEWAY_ENABLED") {
		gw, err := wrapper.StartGateway(objectstorage.GatewayConfig{
			Bind:            config.EnvOr("S3_GATEWAY_BIND", "127.0.0.1:9000"),
			AccessKeyID:     os.Getenv("S3_GATEWAY_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("S3_GATEWAY_SECRET_ACCESS_KEY"),
			Region:          config.EnvOr("S3_GATEWAY_REGION", "us-east-1"),
		})
		if err != nil {
			_ = wrapper.Close()
			return nil, fmt.Errorf("S3 gateway: %w", err)
		}
		rt.Gateway = gw
		fmt.Printf("[STORAGE] S3 gateway on http://%s (bucket %q)\n", gw.Addr(), wrapper.Bucket())
	}

	go func() {
		for range time.Tick(5 * time.Minute) {
			rt.Media.Sweep(15 * time.Minute)
		}
	}()
	return rt, nil
}

func (rt *MediaRuntime) Close() {
	if rt.Gateway != nil {
		_ = rt.Gateway.Close()
	}
	_ = rt.Wrapper.Close()
}

func (rt *MediaRuntime) CloseOnSignal() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ch
		fmt.Println("[STORAGE] shutting down")
		rt.shutdownMu.Lock()
		hooks := append([]func(){}, rt.onShutdown...)
		rt.shutdownMu.Unlock()
		for _, fn := range hooks {
			fn()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = rt.Media.WorkFlushAll(ctx)
		rt.Close()
		os.Exit(0)
	}()
}
