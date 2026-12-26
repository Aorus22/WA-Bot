package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"wa-bot/internal/config"
	"wa-bot/internal/modules/backup/engine"
	"wa-bot/internal/platform/objectstorage"
	"wa-bot/internal/platform/ws"
)

// PruneGrace keeps chunks a backup that is still running may need.
const PruneGrace = 24 * time.Hour

// Status is the progress of a backup or restore run.
type Status struct {
	Running      bool   `json:"running"`
	Account      string `json:"account,omitempty"`
	AccountIndex int    `json:"accountIndex,omitempty"`
	AccountCount int    `json:"accountCount,omitempty"`
	Percent      int    `json:"percent"`
	Stage        string `json:"stage,omitempty"`
	Item         string `json:"item,omitempty"`
	Done         int64  `json:"done"`
	Total        int64  `json:"total"`
	StartedAt    int64  `json:"startedAt,omitempty"`
	FinishedAt   int64  `json:"finishedAt,omitempty"`
	Summary      string `json:"summary,omitempty"`
	Error        string `json:"error,omitempty"`
}

// Entry is one backup found in a target folder.
type Entry struct {
	Account   string `json:"account"`
	ID        string `json:"id"`
	CreatedAt int64  `json:"createdAt"`
}

// Service runs one backup or restore at a time into a local folder.
type Service struct {
	mu            sync.Mutex
	status        Status
	restoreStatus Status
	accountsRoot  string
	media         objectstorage.Store
	hub           ws.Broadcaster
}

func NewService(accountsRoot string, media objectstorage.Store, hub ws.Broadcaster) *Service {
	if accountsRoot == "" {
		accountsRoot = config.AccountsRoot
	}
	return &Service{accountsRoot: accountsRoot, media: media, hub: hub}
}

func (b *Service) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

func (b *Service) RestoreStatus() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.restoreStatus
}

func (b *Service) StartRestore(target, account, id string) error {
	if target == "" || !filepath.IsAbs(target) {
		return fmt.Errorf("choose a backup folder (absolute path)")
	}
	if account == "" || id == "" {
		return fmt.Errorf("choose a backup to restore")
	}
	db := filepath.Join(b.accountsRoot, account, "database", engine.MessagesFile)
	if _, err := os.Stat(db); err != nil {
		return fmt.Errorf("account %s is not linked on this device; log in with it first", account)
	}
	b.mu.Lock()
	if b.restoreStatus.Running || b.status.Running {
		b.mu.Unlock()
		return fmt.Errorf("a backup or restore is already running")
	}
	b.restoreStatus = Status{Running: true, Account: account, StartedAt: time.Now().UnixMilli()}
	b.mu.Unlock()

	go func() {
		rep, err := engine.Merge(context.Background(), engine.LocalFolder{Root: target}, account, id,
			engine.MergeTarget{MessagesDB: db, Media: mergeMedia(b.media)},
			engine.Options{WorkDir: "tmp", Progress: func(p engine.Progress) {
				b.mu.Lock()
				defer b.mu.Unlock()
				b.restoreStatus.Stage, b.restoreStatus.Item = p.Stage, p.Item
				b.restoreStatus.Done, b.restoreStatus.Total = p.Done, p.Total
				b.restoreStatus.Percent = RestorePercent(p.Stage, p.Done, p.Total)
			}})
		b.mu.Lock()
		b.restoreStatus.Running = false
		b.restoreStatus.FinishedAt = time.Now().UnixMilli()
		if err != nil {
			b.restoreStatus.Error = err.Error()
		} else {
			b.restoreStatus.Percent = 100
			b.restoreStatus.Summary = MergeSummary(rep)
		}
		b.mu.Unlock()
		if err == nil && b.hub != nil {
			b.hub.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "restored"})
		}
	}()
	return nil
}

// RestorePercent folds a merge stage into 0..99.
func RestorePercent(stage string, done, total int64) int {
	switch stage {
	case "chat":
		return 10
	case "merge":
		return 40
	case "media":
		if total > 0 {
			return 40 + int(float64(done)/float64(total)*59)
		}
		return 40
	}
	return 0
}

func MergeSummary(r *engine.MergeReport) string {
	var rows, present int64
	for _, n := range r.Added {
		rows += n
	}
	for _, n := range r.Present {
		present += n
	}
	out := fmt.Sprintf("%d messages, chats and contacts added (%d were already here)\n%d media added (%d were already here)",
		rows, present, r.MediaAdded, r.MediaPresent)
	if len(r.Lost) > 0 {
		out += fmt.Sprintf("\n%d parts of the backup could not be read and were skipped", len(r.Lost))
	}
	return out
}

func mergeMedia(s objectstorage.Store) engine.MergeMedia {
	if s == nil {
		return nil
	}
	return s
}

func (b *Service) Start(target string, keep int) error {
	if target == "" || !filepath.IsAbs(target) {
		return fmt.Errorf("choose a backup folder (absolute path)")
	}
	b.mu.Lock()
	if b.status.Running || b.restoreStatus.Running {
		b.mu.Unlock()
		return fmt.Errorf("a backup or restore is already running")
	}
	b.status = Status{Running: true, StartedAt: time.Now().UnixMilli()}
	b.mu.Unlock()

	go func() {
		summary, err := b.run(context.Background(), engine.LocalFolder{Root: target}, keep)
		b.mu.Lock()
		defer b.mu.Unlock()
		b.status.Running = false
		b.status.FinishedAt = time.Now().UnixMilli()
		if err == nil {
			b.status.Percent = 100
		}
		b.status.Summary = summary
		if err != nil {
			b.status.Error = err.Error()
		}
	}()
	return nil
}

var stageSpan = map[string]struct{ start, share float64 }{
	"snapshot": {0, 0.05},
	"chat":     {0.05, 0.40},
	"media":    {0.45, 0.50},
	"manifest": {0.95, 0.05},
}

// OverallPercent folds the account, stage and its done/total into 0..100.
func OverallPercent(index, count int, stage string, done, total int64) int {
	if count < 1 {
		return 0
	}
	within := 0.0
	if span, ok := stageSpan[stage]; ok {
		within = span.start
		if total > 0 {
			within += span.share * float64(done) / float64(total)
		}
	}
	pct := (float64(index-1) + within) / float64(count) * 100
	if pct > 99 {
		pct = 99
	}
	return int(pct)
}

func (b *Service) progress(account string, index, count int) func(engine.Progress) {
	return func(p engine.Progress) {
		b.mu.Lock()
		b.status.Account, b.status.Stage, b.status.Item = account, p.Stage, p.Item
		b.status.Done, b.status.Total = p.Done, p.Total
		b.status.AccountIndex, b.status.AccountCount = index, count
		b.status.Percent = OverallPercent(index, count, p.Stage, p.Done, p.Total)
		b.mu.Unlock()
	}
}

func (b *Service) run(ctx context.Context, target engine.LocalFolder, keep int) (string, error) {
	accounts, err := ListAccounts(b.accountsRoot)
	if err != nil {
		return "", err
	}
	if len(accounts) == 0 {
		return "", fmt.Errorf("no account to back up")
	}
	cfg := config.ObjectStorageConfigFromEnv()
	pa, err := objectstorage.OpenPerAccount(cfg.SQLitePath, cfg.PendingSQLitePath, objectstorage.SQLiteOptions{SkipRecovery: true})
	if err != nil {
		return "", err
	}
	defer pa.Close()

	var done []string
	var failed []string
	for i, acct := range accounts {
		media, err := pa.Existing(acct)
		if err != nil {
			return "", err
		}
		rep, err := engine.Backup(ctx, target, engine.Source{
			Account:    acct,
			MessagesDB: filepath.Join(b.accountsRoot, acct, "database", engine.MessagesFile),
			AppDB:      filepath.Join("database", engine.AppFile),
			Media:      media,
		}, engine.Options{WorkDir: "tmp", Progress: b.progress(acct, i+1, len(accounts))})
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", acct, err))
			continue
		}
		done = append(done, fmt.Sprintf("%s: %d messages rows, %d media (%.1f MiB)", acct, rep.Rows, rep.MediaObjects, float64(rep.MediaBytes)/(1<<20)))
	}
	if len(failed) > 0 {
		return strings.Join(done, "\n"), fmt.Errorf("%s", strings.Join(failed, "; "))
	}
	if keep > 0 {
		if _, err := engine.Prune(ctx, target, keep, PruneGrace, time.Now()); err != nil {
			return strings.Join(done, "\n"), fmt.Errorf("backup done, cleanup failed: %w", err)
		}
	}
	return strings.Join(done, "\n"), nil
}

func (b *Service) List(ctx context.Context, target string) ([]Entry, error) {
	if target == "" || !filepath.IsAbs(target) {
		return nil, fmt.Errorf("choose a backup folder (absolute path)")
	}
	list, err := engine.ListBackups(ctx, engine.LocalFolder{Root: target}, "")
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(list))
	for _, mi := range list {
		out = append(out, Entry{Account: mi.Account, ID: mi.ID, CreatedAt: mi.CreatedAt().UnixMilli()})
	}
	return out, nil
}

// ListAccounts returns all account IDs that have a chat database.
func ListAccounts(accountsRoot string) ([]string, error) {
	entries, err := os.ReadDir(accountsRoot)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || objectstorage.ValidateAccountID(e.Name()) != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(accountsRoot, e.Name(), "database", engine.MessagesFile)); err == nil {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
