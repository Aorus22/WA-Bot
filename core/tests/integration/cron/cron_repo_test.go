package cron_test

import (
	"context"
	"path/filepath"
	"testing"

	"wa-bot/internal/modules/cron"
	"wa-bot/internal/modules/cron/model"
	"wa-bot/internal/modules/cron/repository"
	"wa-bot/internal/platform/database"
)

// Regression test for the bug in legacy app_store.go where DeleteCron omitted
// the id argument from db.ExecContext(ctx, query).
func TestDeleteCronDeletesOnlyTargetedJob(t *testing.T) {
	appDB, err := database.OpenAppDB(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = appDB.Close() })
	if err := appDB.Migrate(cron.Migrate); err != nil {
		t.Fatal(err)
	}

	repo := repository.NewStore(appDB)
	ctx := context.Background()
	for _, j := range []*model.CronJob{
		{ID: "job-1", Name: "First", Schedule: "* * * * *", Script: "print(1)", IsActive: true},
		{ID: "job-2", Name: "Second", Schedule: "0 * * * *", Script: "print(2)", IsActive: true},
	} {
		if err := repo.CreateCron(ctx, j); err != nil {
			t.Fatalf("create %s: %v", j.ID, err)
		}
	}

	if err := repo.DeleteCron(ctx, "job-1"); err != nil {
		t.Fatalf("delete job-1: %v", err)
	}
	got1, err := repo.GetCronByID(ctx, "job-1")
	if err != nil || got1 != nil {
		t.Fatalf("job-1 should be deleted, got %+v err=%v", got1, err)
	}
	got2, err := repo.GetCronByID(ctx, "job-2")
	if err != nil || got2 == nil || got2.Name != "Second" {
		t.Fatalf("job-2 should remain intact, got %+v err=%v", got2, err)
	}
}
