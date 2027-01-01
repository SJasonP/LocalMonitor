package aiusage

import (
	"context"
	"log"
	"os"
	"sync"
	"time"
)

const (
	scanInterval        = 2 * time.Minute
	pricingSyncInterval = 24 * time.Hour
)

type SyncResult struct {
	ScannedFiles int    `json:"scanned_files"`
	UpdatedFiles int    `json:"updated_files"`
	SkippedFiles int    `json:"skipped_files"`
	ErrorFiles   int    `json:"error_files"`
	SyncedAt     string `json:"synced_at"`
}

type Scanner struct {
	store     *Store
	providers []FileProvider
	priceBook *PriceBook

	mu      sync.Mutex
	syncMu  sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
}

func NewScanner(store *Store, providers []FileProvider, priceBook *PriceBook) *Scanner {
	return &Scanner{
		store:     store,
		providers: providers,
		priceBook: priceBook,
	}
}

func (s *Scanner) SyncLogs(ctx context.Context) (SyncResult, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	res := SyncResult{SyncedAt: time.Now().Format(time.RFC3339)}
	states, err := s.store.GetFileStateMap()
	if err != nil {
		return res, err
	}

	for _, p := range s.providers {
		if ctx.Err() != nil {
			break
		}
		files, err := p.DiscoverFiles()
		if err != nil {
			continue
		}
		for _, f := range files {
			if ctx.Err() != nil {
				break
			}
			res.ScannedFiles++
			info, err := os.Stat(f.Path)
			if err != nil {
				res.ErrorFiles++
				continue
			}
			size := info.Size()
			modNano := info.ModTime().UnixNano()

			if prev, ok := states[f.Path]; ok && prev.FileSize == size && prev.ModTimeNano == modNano {
				// Still refresh metadata in case a Codex thread was renamed in the desktop app.
				_ = s.store.UpsertSessionMetadata(f.Provider, f.SessionID, f.ProviderName, f.Title, f.Cwd)
				res.SkippedFiles++
				continue
			}

			pf, err := p.ParseDiscovered(f)
			if err != nil {
				res.ErrorFiles++
				continue
			}
			title := f.Title
			if title == "" {
				title = pf.Title
			}
			if title == "" {
				title = f.SessionID
			}
			cwd := f.Cwd
			if cwd == "" {
				cwd = pf.Cwd
			}
			var startedISO, updatedISO string
			if !pf.StartedAt.IsZero() {
				startedISO = pf.StartedAt.Format(time.RFC3339)
			}
			if !pf.UpdatedAt.IsZero() {
				updatedISO = pf.UpdatedAt.Format(time.RFC3339)
			} else if !f.UpdatedAt.IsZero() {
				updatedISO = f.UpdatedAt.Format(time.RFC3339)
			}

			rows := pf.MinuteModelRows
			if rows == nil {
				rows = buildStoredMinuteRows(f.Provider, f.SessionID, pf.Minutes)
			}
			err = s.store.ReplaceSessionData(
				FileState{
					Path:        f.Path,
					Provider:    f.Provider,
					SessionID:   f.SessionID,
					FileSize:    size,
					ModTimeNano: modNano,
				},
				StoredSession{
					Provider:     f.Provider,
					SessionID:    f.SessionID,
					ProviderName: f.ProviderName,
					Title:        title,
					Cwd:          cwd,
					StartedAt:    startedISO,
					UpdatedAt:    updatedISO,
				},
				rows,
			)
			if err != nil {
				res.ErrorFiles++
				continue
			}
			res.UpdatedFiles++
		}
	}
	return res, nil
}

func (s *Scanner) Start(parentCtx context.Context) {
	s.mu.Lock()
	ctx, cancel := context.WithCancel(parentCtx)
	s.cancel = cancel
	s.done = make(chan struct{})
	done := s.done
	s.mu.Unlock()

	go func() {
		defer close(done)
		log.Println("aiusage incremental scanner started")

		// Initial sync of local session logs.
		if res, err := s.SyncLogs(ctx); err != nil {
			log.Printf("aiusage initial scan error: %v", err)
		} else {
			log.Printf("aiusage initial scan done: scanned=%d updated=%d skipped=%d", res.ScannedFiles, res.UpdatedFiles, res.SkippedFiles)
		}

		// Background sync of public models.dev pricing if missing or stale (>24h).
		meta := s.store.GetPricingMeta()
		needsPricing := meta.ModelCount == 0
		if !needsPricing && meta.LastSyncedAt != "" {
			if t, err := time.Parse(time.RFC3339, meta.LastSyncedAt); err == nil {
				if time.Since(t) > pricingSyncInterval {
					needsPricing = true
				}
			}
		}
		if needsPricing && s.priceBook != nil && ctx.Err() == nil {
			if pm, err := s.priceBook.SyncFromURL(ctx, s.store, ModelsDevURL); err != nil {
				log.Printf("aiusage initial pricing sync skipped (using fallback): %v", err)
			} else {
				log.Printf("aiusage synced %d model prices from %s", pm.ModelCount, pm.SourceURL)
			}
		}

		ticker := time.NewTicker(scanInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				log.Println("aiusage incremental scanner stopped")
				return
			case <-ticker.C:
				_, _ = s.SyncLogs(ctx)
			}
		}
	}()
}

func (s *Scanner) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
