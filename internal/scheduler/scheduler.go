package scheduler

import (
	"context"
	"time"
)

type Job struct {
	Name     string
	Interval time.Duration
	Run      func(context.Context)
}

type Scheduler struct {
	jobs []Job
}

func New(jobs []Job) *Scheduler {
	return &Scheduler{jobs: jobs}
}

func (s *Scheduler) Start(ctx context.Context) {
	for _, job := range s.jobs {
		j := job
		if j.Interval <= 0 || j.Run == nil {
			continue
		}
		go func() {
			t := time.NewTicker(j.Interval)
			defer t.Stop()
			j.Run(ctx)
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					j.Run(ctx)
				}
			}
		}()
	}
}
