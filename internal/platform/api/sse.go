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
	maxSSESubs     = 4
	sseSubBufSize  = 64
	sseMetricsTick = 5 * time.Second
	ssePingTick    = 15 * time.Second
)

// SSEBroker fans out live DNS query events to up to maxSSESubs clients without ever blocking DNS workers.
type SSEBroker struct {
	mu     sync.RWMutex
	recent []dns.QueryEvent
	head   int
	count  int
	subs   map[chan *dns.QueryEvent]struct{}
}

// NewSSEBroker initializes a bounded Live DNS event ring buffer and pub/sub broker.
func NewSSEBroker() *SSEBroker {
	return &SSEBroker{
		recent: make([]dns.QueryEvent, recentDNSCap),
		subs:   make(map[chan *dns.QueryEvent]struct{}),
	}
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
	for ch := range b.subs {
		select {
		case ch <- ev:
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

// Subscribe registers a new SSE listener unless maxSSESubs is reached.
func (b *SSEBroker) Subscribe() (events <-chan *dns.QueryEvent, unsub func(), ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.subs) >= maxSSESubs {
		return nil, nil, false
	}
	ch := make(chan *dns.QueryEvent, sseSubBufSize)
	b.subs[ch] = struct{}{}
	unsub = func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
	return ch, unsub, true
}

func (s *Server) handleDNSRecent(w http.ResponseWriter, _ *http.Request) {
	if s.broker == nil {
		writeJSON(w, http.StatusOK, map[string]any{"events": []dns.QueryEvent{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": s.broker.RecentDNS()})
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

	evCh, unsub, allowed := s.broker.Subscribe()
	if !allowed {
		writeError(w, http.StatusTooManyRequests, "too many active SSE streams (max 4)")
		return
	}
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
