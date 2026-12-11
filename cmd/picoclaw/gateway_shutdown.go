package main

import (
	"context"
	"time"
)

const gatewayShutdownGrace = 5 * time.Minute

type gatewayJobDrainer interface {
	BeginDrain()
	DrainAcknowledged(context.Context) error
}

func drainGatewayJobs(jobs gatewayJobDrainer, stopScheduled func()) error {
	ctx, cancel := context.WithTimeout(context.Background(), gatewayShutdownGrace)
	defer cancel()
	return drainGatewayJobsWithContext(ctx, jobs, stopScheduled)
}

func drainGatewayJobsWithContext(ctx context.Context, jobs gatewayJobDrainer, stopScheduled func()) error {
	if jobs != nil {
		jobs.BeginDrain()
	}
	stopScheduled()
	if jobs == nil {
		return nil
	}
	return jobs.DrainAcknowledged(ctx)
}
