package service

import (
	"context"
	"fmt"
	"sync"

	"github.com/robfig/cron/v3"

	"wa-bot/internal/modules/cron/repository"
)

type ScriptRunner interface {
	RunCronScript(ctx context.Context, script string)
}

type Scheduler struct {
	cronRepo repository.Repository
	runner   ScriptRunner
	cron     *cron.Cron
	entryIDs map[string]cron.EntryID
	mu       sync.Mutex
}

func NewScheduler(cronRepo repository.Repository, runner ScriptRunner) *Scheduler {
	parser := cron.NewParser(
		cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
	)
	return &Scheduler{
		cronRepo: cronRepo,
		runner:   runner,
		cron:     cron.New(cron.WithParser(parser)),
		entryIDs: make(map[string]cron.EntryID),
	}
}

func (c *Scheduler) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.cron == nil {
		parser := cron.NewParser(
			cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
		)
		c.cron = cron.New(cron.WithParser(parser))
	}
	if err := c.loadJobs(); err != nil {
		return err
	}
	c.cron.Start()
	fmt.Println("Cron scheduler started")
	return nil
}

func (c *Scheduler) Stop() {
	if c.cron != nil {
		c.cron.Stop()
	}
}

func (c *Scheduler) Reload() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.cron != nil {
		c.cron.Stop()
	}
	parser := cron.NewParser(
		cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
	)
	c.cron = cron.New(cron.WithParser(parser))
	c.entryIDs = make(map[string]cron.EntryID)

	if err := c.loadJobs(); err != nil {
		return err
	}
	c.cron.Start()
	fmt.Println("Cron scheduler reloaded")
	return nil
}

func (c *Scheduler) loadJobs() error {
	jobs, err := c.cronRepo.GetAllCron(context.Background())
	if err != nil {
		return fmt.Errorf("failed to fetch cron jobs: %v", err)
	}
	for _, job := range jobs {
		if !job.IsActive {
			continue
		}
		jobCopy := job
		entryID, err := c.cron.AddFunc(job.Schedule, func() {
			fmt.Printf("[CRON] Running job: %s\n", jobCopy.Name)
			c.runner.RunCronScript(context.Background(), jobCopy.Script)
		})
		if err != nil {
			fmt.Printf("[CRON] Failed to schedule job %s: %v\n", job.Name, err)
			continue
		}
		c.entryIDs[job.ID] = entryID
		fmt.Printf("[CRON] Scheduled job: %s (%s)\n", job.Name, job.Schedule)
	}
	return nil
}
