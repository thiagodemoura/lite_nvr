package services

import (
	"context"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"log"
	"sync"
	"time"
)

// Cleaner runs the cleanup on the cron schedule saved in the Settings screen or,
// without one, every cleanup_seconds. It also runs once shortly after start.
type Cleaner struct {
	cfg        *config.Config
	store      *models.Store
	reg        *Registry
	reload     chan struct{}
	startDelay time.Duration

	mu   sync.Mutex
	next time.Time
}

func NewCleaner(cfg *config.Config, store *models.Store, reg *Registry) *Cleaner {
	return &Cleaner{cfg: cfg, store: store, reg: reg, reload: make(chan struct{}, 1), startDelay: 30 * time.Second}
}

// Reload makes the running cleaner pick up a changed schedule.
func (cl *Cleaner) Reload() {
	select {
	case cl.reload <- struct{}{}:
	default:
	}
}

// NextRun is when the next cleanup is due (zero before Run starts).
func (cl *Cleaner) NextRun() time.Time {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	return cl.next
}

func (cl *Cleaner) after(now time.Time) time.Time {
	rs, err := cl.store.Retention()
	if err != nil {
		log.Printf("limpeza: não consegui ler o agendamento: %v", err)
	} else if rs.CleanupCron != "" {
		s, err := models.ParseCron(rs.CleanupCron)
		if err == nil {
			return s.Next(now)
		}
		log.Printf("limpeza: %v; usando o intervalo padrão", err)
	}
	return now.Add(time.Duration(cl.cfg.CleanupSeconds) * time.Second)
}

func (cl *Cleaner) Run(ctx context.Context) {
	startAt := time.Now().Add(cl.startDelay)
	started := false
	for {
		next := startAt
		if started {
			next = cl.after(time.Now())
		} else if s := cl.after(time.Now()); s.Before(next) {
			next = s
		}
		cl.mu.Lock()
		cl.next = next
		cl.mu.Unlock()

		t := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-cl.reload:
			t.Stop()
		case <-t.C:
			cl.runOnce()
			started = true
		}
	}
}

func (cl *Cleaner) runOnce() {
	rs, err := cl.store.Retention()
	if err != nil {
		log.Printf("limpeza: não consegui ler a retenção, nada foi apagado: %v", err)
		return
	}
	cleanOnce(cl.cfg, rs, cl.reg.All())
}
