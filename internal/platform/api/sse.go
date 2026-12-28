// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/dns"
)

const (
	recentDNSCap   = 100
	maxSSESubs     = 8
	sseSubBufSize  = 64
	sseMetricsTick = 5 * time.Second
	ssePingTick    = 15 * time.Second
)

type sseSubscriber struct {
	seq  uint64
	ch   chan *dns.QueryEvent
	done chan struct{}
}

// SSEBroker fans out live DNS query events to up to maxSSESubs clients without ever blocking DNS workers.
type SSEBroker struct {
	mu           sync.RWMutex
	recent       []dns.QueryEvent
	head         int
	count        int
	hydratedOnly bool
	nextSeq      uint64
	subs         map[uint64]*sseSubscriber
}

// NewSSEBroker initializes a bounded Live DNS event ring buffer and pub/sub broker.
func NewSSEBroker() *SSEBroker {
	return &SSEBroker{
		recent: make([]dns.QueryEvent, recentDNSCap),
		subs:   make(map[uint64]*sseSubscriber),
	}
}

// Hydrate seeds the recent ring buffer with historical query events loaded from disk on startup.
func (b *SSEBroker) Hydrate(events []dns.QueryEvent) {
	if len(events) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.count > 0 {
		return
	}
	if len(events) > len(b.recent) {
		events = events[len(events)-len(b.recent):]
	}
	for i := range events {
		b.recent[b.head] = events[i]
		b.head = (b.head + 1) % len(b.recent)
		if b.count < len(b.recent) {
			b.count++
		}
	}
	b.hydratedOnly = true
}

// IsHydratedOnly reports whether the ring buffer currently holds only disk-hydrated history.
func (b *SSEBroker) IsHydratedOnly() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.hydratedOnly && b.count > 0
}

// PublishDNS stores ev in the recent ring buffer and broadcasts non-blockingly to active subscribers.
func (b *SSEBroker) PublishDNS(ev *dns.QueryEvent) {
	if ev == nil {
		return
	}
	b.mu.Lock()
	b.recent[b.head] = *ev
	b.head = (b.head + 1) % len(b.recent)
	if b.count < len(b.recent) {
		b.count++
	}
	b.hydratedOnly = false
	for _, sub := range b.subs {
		select {
		case sub.ch <- ev:
		default:
			// Drop on full channel to guarantee zero backpressure on the DNS hot path.
		}
	}
	b.mu.Unlock()
}

// RecentDNS returns the last buffered DNS events in newest-first order.
func (b *SSEBroker) RecentDNS() []dns.QueryEvent {
	b.mu.RLock()
	defer b.mu.RUnlock()

	out := make([]dns.QueryEvent, 0, b.count)
	for i := 0; i < b.count; i++ {
		idx := (b.head - 1 - i + len(b.recent)) % len(b.recent)
		out = append(out, b.recent[idx])
	}
	return out
}

// Subscribe registers a new SSE listener, evicting the oldest subscriber when maxSSESubs is reached.
func (b *SSEBroker) Subscribe() (events <-chan *dns.QueryEvent, unsub func(), ok bool) {
	evCh, _, unsubFn := b.subscribeWithEvict()
	return evCh, unsubFn, true
}

func (b *SSEBroker) subscribeWithEvict() (events <-chan *dns.QueryEvent, evicted <-chan struct{}, unsub func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.subs) >= maxSSESubs {
		var oldestID uint64
		var oldest *sseSubscriber
		for id, sub := range b.subs {
			if oldest == nil || sub.seq < oldest.seq {
				oldestID = id
				oldest = sub
			}
		}
		if oldest != nil {
			delete(b.subs, oldestID)
			close(oldest.done)
		}
	}
	b.nextSeq++
	id := b.nextSeq
	sub := &sseSubscriber{
		seq:  id,
		ch:   make(chan *dns.QueryEvent, sseSubBufSize),
		done: make(chan struct{}),
	}
	b.subs[id] = sub
	unsub = func() {
		b.mu.Lock()
		if cur, exists := b.subs[id]; exists && cur == sub {
			delete(b.subs, id)
		}
		b.mu.Unlock()
	}
	return sub.ch, sub.done, unsub
}

func (s *Server) handleDNSRecent(w http.ResponseWriter, r *http.Request) {
	events := []dns.QueryEvent{}
	if s.broker != nil {
		events = s.broker.RecentDNS()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":  events,
		"context": s.buildDNSContext(r),
	})
}

func (s *Server) handleDNSStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	if s.broker == nil {
		writeError(w, http.StatusServiceUnavailable, "DNS event stream unavailable")
		return
	}

	evCh, evicted, unsub := s.broker.subscribeWithEvict()
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	metricsTicker := time.NewTicker(sseMetricsTick)
	pingTicker := time.NewTicker(ssePingTick)
	defer metricsTicker.Stop()
	defer pingTicker.Stop()

	ctx := r.Context()
	sess, _ := ctx.Value(sessionCtxKey{}).(Session)
	isSessionValid := func() bool {
		if sess.ID == "" {
			return true
		}
		_, valid := s.auth.ValidateSession(sess.ID)
		return valid
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-evicted:
			return
		case ev := <-evCh:
			if !isSessionValid() {
				return
			}
			writeSSEEvent(w, flusher, "dns_query", ev)
		case <-metricsTicker.C:
			if !isSessionValid() {
				return
			}
			if s.deps.Hub != nil {
				writeSSEEvent(w, flusher, "metrics_tick", s.deps.Hub.Latest())
			}
		case <-pingTicker.C:
			if !isSessionValid() {
				return
			}
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, eventName string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, data)
	flusher.Flush()
}
