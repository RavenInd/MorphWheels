package main

import (
	"context"
	"fmt"
	"time"
)

type captureProbe func(context.Context, string) ([]string, string, error)

func awaitPW(ctx context.Context, pid string, probe captureProbe, limit, gap time.Duration) ([]string, error) {
	c, stop := context.WithTimeout(ctx, limit)
	defer stop()
	t := time.Now()
	var last *routeFailure
	tries := 0
	for c.Err() == nil && tries < 16 {
		tries++
		args, _, err := probe(c, pid)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil && c.Err() == nil {
			return args, nil
		}
		if err == nil {
			break
		}
		failure, ok := err.(*routeFailure)
		if !ok {
			return nil, err
		}
		if last == nil || failure.code != "PW17" {
			last = failure
		}
		if !failure.retry || c.Err() != nil || tries >= 16 {
			break
		}
		if waitFor(c, gap) != nil {
			break
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if last == nil {
		last = routeFail("PW17", "Превышено время ожидания PipeWire", false)
	}
	return nil, routeFail(last.code, fmt.Sprintf("%s · проб %d за %d мс", last.detail, tries, time.Since(t).Milliseconds()), false)
}
