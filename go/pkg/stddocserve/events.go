package stddocserve

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type sseEvent struct {
	Event string
	Data  []byte
}

func sanitizeSSEEventType(eventType string) string {
	eventType = strings.TrimSpace(eventType)
	var b strings.Builder
	for i := 0; i < len(eventType); i++ {
		c := eventType[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "message"
	}
	return b.String()
}

func collapseSSEPayloadLines(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("\r"), nil)
	b = bytes.ReplaceAll(b, []byte("\n"), []byte(" "))
	return b
}

// PublishEvent pushes a Server-Sent Event (e.g. "reload", "feedback",
// "presence") to all currently connected subscribers of slug AND to host-wide
// multiplexed subscribers (/api/v1/events). Returns the number of active
// subscribers that accepted the event.
func (h *Host) PublishEvent(slug, eventType string, data any) int {
	eventType = sanitizeSSEEventType(eventType)
	payload, err := json.Marshal(data)
	if err != nil {
		payload = []byte("{}")
	}
	payload = collapseSSEPayloadLines(payload)
	ev := sseEvent{Event: eventType, Data: payload}

	muxPayload, err := json.Marshal(struct {
		Slug string          `json:"slug"`
		Data json.RawMessage `json:"data"`
	}{
		Slug: slug,
		Data: json.RawMessage(payload),
	})
	if err != nil {
		muxPayload = []byte("{}")
	}
	muxPayload = collapseSSEPayloadLines(muxPayload)
	muxEv := sseEvent{Event: eventType, Data: muxPayload}

	h.sseMu.RLock()
	subs := h.sseSubs[slug]
	allSubs := h.sseAllSubs
	if len(subs) == 0 && len(allSubs) == 0 {
		h.sseMu.RUnlock()
		return 0
	}
	delivered := 0
	for ch := range subs {
		select {
		case ch <- ev:
			delivered++
		default:
			// Slow consumer: never block the publisher.
		}
	}
	for ch := range allSubs {
		select {
		case ch <- muxEv:
			delivered++
		default:
			// Slow consumer: never block the publisher.
		}
	}
	h.sseMu.RUnlock()
	return delivered
}

func (h *Host) subscribeAllSSE() chan sseEvent {
	ch := make(chan sseEvent, 64)
	h.sseMu.Lock()
	if h.sseAllSubs == nil {
		h.sseAllSubs = make(map[chan sseEvent]struct{})
	}
	h.sseAllSubs[ch] = struct{}{}
	h.sseMu.Unlock()
	return ch
}

func (h *Host) unsubscribeAllSSE(ch chan sseEvent) {
	h.sseMu.Lock()
	if _, exists := h.sseAllSubs[ch]; exists {
		delete(h.sseAllSubs, ch)
		close(ch)
	}
	h.sseMu.Unlock()
}

func (h *Host) subscribeSSE(slug string) chan sseEvent {
	ch := make(chan sseEvent, 32)
	h.sseMu.Lock()
	if h.sseSubs[slug] == nil {
		h.sseSubs[slug] = make(map[chan sseEvent]struct{})
	}
	h.sseSubs[slug][ch] = struct{}{}
	h.sseMu.Unlock()
	return ch
}

func (h *Host) unsubscribeSSE(slug string, ch chan sseEvent) {
	h.sseMu.Lock()
	if subs, ok := h.sseSubs[slug]; ok {
		if _, exists := subs[ch]; exists {
			delete(subs, ch)
			close(ch)
		}
		if len(subs) == 0 {
			delete(h.sseSubs, slug)
		}
	}
	h.sseMu.Unlock()
}

func (h *Host) closeSlugSubscribers(slug string) {
	h.sseMu.Lock()
	subs := h.sseSubs[slug]
	delete(h.sseSubs, slug)
	for ch := range subs {
		close(ch)
	}
	h.sseMu.Unlock()
}

func (h *Host) handleAllEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Connection", "keep-alive")
	SetBaseSecurityHeaders(w.Header())
	h.applyCORS(w, r)
	w.WriteHeader(http.StatusOK)

	hello, _ := json.Marshal(map[string]any{"scope": "all", "ts": time.Now().Unix()})
	_, _ = fmt.Fprintf(w, "event: connected\ndata: %s\n\n", hello)
	flusher.Flush()

	ch := h.subscribeAllSSE()
	defer h.unsubscribeAllSSE(ch)

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, ev.Data)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = fmt.Fprintf(w, ": ping %d\n\n", time.Now().Unix())
			flusher.Flush()
		}
	}
}

func (h *Host) handleEvents(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != http.MethodGet {
		h.writeJSON(w, r, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if _, ok := h.Get(slug); !ok {
		h.writeJSON(w, r, http.StatusNotFound, map[string]any{"ok": false, "error": "mount not found"})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Connection", "keep-alive")
	SetBaseSecurityHeaders(w.Header())
	h.applyCORS(w, r)
	w.WriteHeader(http.StatusOK)

	// Send initial handshake event so clients and tests know the stream is live.
	hello, _ := json.Marshal(map[string]any{"slug": slug, "ts": time.Now().Unix()})
	_, _ = fmt.Fprintf(w, "event: connected\ndata: %s\n\n", hello)
	flusher.Flush()

	ch := h.subscribeSSE(slug)
	defer h.unsubscribeSSE(slug, ch)

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, ev.Data)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = fmt.Fprintf(w, ": ping %d\n\n", time.Now().Unix())
			flusher.Flush()
		}
	}
}
