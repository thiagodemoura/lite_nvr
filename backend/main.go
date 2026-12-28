// LiteNVR: a lightweight camera recorder in a single binary.
// It uses Gin for HTTP, SQLite for persistence and FFmpeg to copy video
// (without re-encoding) and to produce small frames for analysis.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const version = "0.2.0"

// commit is filled in at build time (-ldflags "-X main.commit=<sha>"); empty in local builds.
var commit = ""

func main() {
	cfgPath := flag.String("config", envOr("LITENVR_CONFIG", "config.json"), "arquivo de configuração")
	recDef, _ := strconv.ParseBool(os.Getenv("LITENVR_RECORD"))
	record := flag.Bool("record", recDef, "câmeras novas começam gravando (padrão: não grava; também LITENVR_RECORD=true)")
	recDir := flag.String("recordings", os.Getenv("LITENVR_RECORDINGS"), "pasta das gravações (padrão: data_dir da configuração)")
	check := flag.Bool("check", false, "só valida a configuração e sai")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if *recDir != "" {
		cfg.RecordingsDir = filepath.Clean(*recDir)
	}
	if *check {
		fmt.Printf("configuração ok: %d câmera(s), MQTT %v, login %v, gravações em %s\n",
			len(cfg.Cameras), cfg.MQTT != nil, cfg.Auth != nil, cfg.RecordingsDir)
		return
	}
	cfg.RecordDefault = *record
	for _, d := range []string{cfg.DataDir, cfg.RecordingsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	store, err := models.OpenStore(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	log.Printf("banco: %s · gravações: %s", cfg.DBPath, cfg.RecordingsDir)
	if cfg.RecordDefault {
		log.Print("câmeras novas começam gravando (flag -record)")
	} else {
		log.Print("câmeras novas começam sem gravar; ligue por câmera na tela ou no Home Assistant")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	alarm := services.NewAlarm(store, filepath.Join(cfg.DataDir, "state.json"))
	var ha *services.HA
	if cfg.MQTT != nil {
		ha = services.NewHA(cfg.MQTT, alarm)
	}
	hooks := services.Hooks{
		Motion: func(c *services.Camera, on bool) {
			if ha != nil {
				ha.OnChanged(c)
			}
			alarm.Refresh()
		},
		Changed: func(c *services.Camera) {
			if ha != nil {
				ha.OnChanged(c)
			}
			alarm.Refresh()
		},
	}

	reg := services.NewRegistry(ctx, cfg, store, hooks)
	alarm.SetRegistry(reg)
	if ha != nil {
		ha.Attach(reg)
	}
	if err := reg.Load(); err != nil {
		log.Fatal(err)
	}
	if len(reg.All()) == 0 {
		log.Print("nenhuma câmera ainda: abra a tela web e use \"Procurar câmeras\"")
	}

	// marks the disks while they are there, and says so in the log when one is not
	go func() {
		h := services.CheckStorage(cfg, store, reg.All())
		for _, p := range append([]services.PathHealth{h.Recordings, h.Database}, cameraPaths(h.Cameras)...) {
			if !p.OK {
				log.Printf("armazenamento: %s: %s", p.Path, p.Error)
			}
		}
	}()

	var wg sync.WaitGroup
	if ha != nil {
		wg.Add(1)
		go func() { defer wg.Done(); ha.Run(ctx) }()
	}
	wg.Add(1)
	cleaner := services.NewCleaner(cfg, store, reg)
	go func() { defer wg.Done(); cleaner.Run(ctx) }()

	srv := &http.Server{Addr: cfg.Listen, Handler: handler(cfg, reg, alarm, store, cleaner), ReadHeaderTimeout: 10 * time.Second}
	var exitCode atomic.Int32
	go func() {
		log.Printf("LiteNVR ouvindo em %s com %d câmera(s)", cfg.Listen, len(reg.All()))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("erro no servidor web: %v", err)
			exitCode.Store(1)
			stop() // shuts everything down gracefully (closes the MP4 files) instead of exiting at once
		}
	}()

	<-ctx.Done()
	log.Print("encerrando: finalizando gravações...")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	reg.Wait()
	wg.Wait()
	store.Close()
	log.Print("encerrado")
	os.Exit(int(exitCode.Load()))
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func cameraPaths(cameras []services.CameraHealth) (out []services.PathHealth) {
	for _, c := range cameras {
		out = append(out, c.PathHealth)
	}
	return out
}
