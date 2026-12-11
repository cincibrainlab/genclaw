package main

import "context"

type gatewayJobDrainer interface {
	BeginDrain()
	DrainAcknowledged(context.Context) error
}

func drainGatewayJobs(jobs gatewayJobDrainer, stopScheduled func()) error {
	if jobs != nil {
		jobs.BeginDrain()
	}
	stopScheduled()
	if jobs == nil {
		return nil
	}
	return jobs.DrainAcknowledged(context.Background())
}
