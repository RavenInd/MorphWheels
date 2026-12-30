// MorphWheels Perf is a separate, read-only Windows process sampler.
package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	engine = iota
	mic
	editor
	web
	total
)

var names = [...]string{"Клиент и автозапуск", "MorphSession", "Окно", "WebView2", "Все процессы"}

type id struct {
	pid  uint32
	born uint64
}
type process struct {
	pid, parent uint32
	group       int
}
type sample struct {
	group       int
	cpu         uint64
	ws, private float64
}
type frame struct {
	at     time.Time
	tasks  map[id]sample
	errors int
}

// Walk only browser descendants of this app. Retain the creation time for
// already observed children, so we can still count them after the window exits.
func belongs(p process, procs map[uint32]process, known map[uint32]uint64) bool {
	for depth := 0; depth < 32; depth++ {
		if p.group != web {
			return p.group == editor
		}
		if _, ok := known[p.pid]; ok {
			return true
		}
		next, ok := procs[p.parent]
		if !ok {
			return false
		}
		p = next
	}
	return false
}

type group struct {
	cpu, ws, private, maxPrivate float64
	count, maxCount              int
}
type series struct {
	rows               [total + 1]group
	errors, changes, n int
	elapsed            time.Duration
}

func (s *series) add(prev, now frame, cores int) {
	dt := now.at.Sub(prev.at)
	if dt <= 0 || cores < 1 {
		return
	}
	var point [total + 1]group
	for key, p := range now.tasks {
		var ticks uint64
		if old, ok := prev.tasks[key]; ok && p.cpu >= old.cpu {
			ticks = p.cpu - old.cpu
		} else {
			s.changes++
		}
		for _, i := range []int{p.group, total} {
			v := &point[i]
			v.count++
			v.ws += p.ws
			v.private += p.private
			v.cpu += float64(ticks) * 1e-7 / float64(cores)
		}
	}
	for key := range prev.tasks {
		if _, ok := now.tasks[key]; !ok {
			s.changes++
		}
	}
	for i, q := range point {
		row := &s.rows[i]
		row.ws += q.ws
		row.private += q.private
		row.cpu += q.cpu
		row.maxCount = max(row.maxCount, q.count)
		row.count = q.count
		row.maxPrivate = max(row.maxPrivate, q.private)
	}
	s.n++
	s.elapsed += dt
	s.errors += now.errors
}
func (s series) report(b *strings.Builder, label string) {
	fmt.Fprintf(b, "\n%s · %.1f с · интервалов %d · смен %d · ошибок %d\n", label, s.elapsed.Seconds(), s.n, s.changes, s.errors)
	if s.n == 0 {
		return
	}
	for i, v := range s.rows {
		fmt.Fprintf(b, "%s | %d/%d | %.3f | %.1f | %.1f / %.1f\n", names[i], v.count, v.maxCount, 100*v.cpu/s.elapsed.Seconds(), v.ws/float64(s.n), v.private/float64(s.n), v.maxPrivate)
	}
}

func suspension(previous, current string) string {
	if previous == "" || !strings.HasPrefix(current, previous) {
		return "нет данных"
	}
	last := "нет подтверждения"
	for _, line := range strings.Split(current[len(previous):], "\n") {
		for _, tag := range []string{"WebView2 suspended", "WebView2 suspension declined", "WebView2 suspension unavailable", "WebView2 hide only"} {
			if strings.HasSuffix(strings.TrimSpace(line), tag) {
				last = tag
			}
		}
	}
	return last
}
