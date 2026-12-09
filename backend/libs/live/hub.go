// Package live 是即時更新（server streaming）的共用基礎設施：
// Hub 把「某個 key 有變動」的訊號分送給訂閱者；Watch 在訊號到達時重新計算並只在值改變時送出。
// 訊號只表示「可能有變動」，不帶資料：訂閱者自行重新查詢，因此漏掉或重複的訊號都不影響正確性。
package live

import "sync"

// Hub 依 key 分送訊號。同一個訂閱者連續收到多次訊號時會合併成一次（channel 緩衝為 1）。
type Hub[K comparable] struct {
	mu   sync.Mutex
	subs map[K]map[*sub]struct{}
	all  map[*sub]struct{}
	// OnFirst／OnLast 在某個 key 第一個訂閱者加入、最後一個離開時呼叫（在鎖外、依序呼叫），
	// 用來向外部來源（例如 Redis pub/sub）訂閱或取消。可為 nil。
	OnFirst, OnLast func(K)
	hooks           sync.Mutex
}

type sub struct{ ch chan struct{} }

func NewHub[K comparable]() *Hub[K] {
	return &Hub[K]{subs: map[K]map[*sub]struct{}{}, all: map[*sub]struct{}{}}
}

// Subscribe 訂閱 keys 中任一個的訊號；回傳的 cancel 必須呼叫。
func (h *Hub[K]) Subscribe(keys ...K) (<-chan struct{}, func()) {
	s := &sub{ch: make(chan struct{}, 1)}
	var first []K
	h.mu.Lock()
	h.all[s] = struct{}{}
	for _, k := range keys {
		m, ok := h.subs[k]
		if !ok {
			m = map[*sub]struct{}{}
			h.subs[k] = m
			first = append(first, k)
		}
		m[s] = struct{}{}
	}
	h.mu.Unlock()
	h.run(h.OnFirst, first)

	var once sync.Once
	return s.ch, func() {
		once.Do(func() {
			var last []K
			h.mu.Lock()
			delete(h.all, s)
			for _, k := range keys {
				if m, ok := h.subs[k]; ok {
					delete(m, s)
					if len(m) == 0 {
						delete(h.subs, k)
						last = append(last, k)
					}
				}
			}
			h.mu.Unlock()
			h.run(h.OnLast, last)
		})
	}
}

func (h *Hub[K]) run(fn func(K), keys []K) {
	if fn == nil || len(keys) == 0 {
		return
	}
	h.hooks.Lock()
	defer h.hooks.Unlock()
	for _, k := range keys {
		fn(k)
	}
}

// Notify 通知 key 的所有訂閱者。不會阻塞。
func (h *Hub[K]) Notify(key K) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs[key] {
		signal(s.ch)
	}
}

// NotifyAll 通知所有訂閱者（例如來源斷線重連後，可能漏掉了訊號）。
func (h *Hub[K]) NotifyAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.all {
		signal(s.ch)
	}
}

// Keys 回傳目前有訂閱者的 key（來源重連後重新訂閱用）。
func (h *Hub[K]) Keys() []K {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]K, 0, len(h.subs))
	for k := range h.subs {
		out = append(out, k)
	}
	return out
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
