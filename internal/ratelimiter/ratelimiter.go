// Package ratelimiter — простой per-key rate limiter на основе golang.org/x/time/rate.
// Usage: создайте Manager, затем в HTTP middleware используйте GetLimiterFor(key) и
// или вызовите Wait/Allow/Reserve для клиентской стороны.
package ratelimiter

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// entry хранит limiter и метаинформацию.
type entry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
	// Можно добавить конфиг (r, burst) если нужно менять динамически.
}

// Manager управляет множеством per-key лимитеров.
type Manager struct {
	mu            sync.Mutex
	limiters      map[string]*entry
	cleanupTicker *time.Ticker
	cleanupAfter  time.Duration
	closed        chan struct{}
}

// NewManager создаёт Manager.
// cleanupAfter — период неактивности после которого запись удалится (0 — автоудаление отключено).
// cleanupInterval — как часто проверять (если cleanupAfter==0, ticker не запускается).
func NewManager(cleanupAfter time.Duration, cleanupInterval time.Duration) *Manager {
	m := &Manager{
		limiters:     make(map[string]*entry),
		cleanupAfter: cleanupAfter,
		closed:       make(chan struct{}),
	}
	if cleanupAfter > 0 && cleanupInterval > 0 {
		m.cleanupTicker = time.NewTicker(cleanupInterval)
		go m.cleanupLoop()
	}
	return m
}

// Close останавливает фоновую очистку.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.cleanupTicker != nil {
		m.cleanupTicker.Stop()
	}
	select {
	case <-m.closed:
		// already closed
	default:
		close(m.closed)
	}
	m.mu.Unlock()
}

// getOrCreate возвращает limiter для ключа, создавая при необходимости.
func (m *Manager) getOrCreate(key string, r rate.Limit, burst int) *entry {
	m.mu.Lock()
	defer m.mu.Unlock()

	if e, ok := m.limiters[key]; ok {
		// обновляем lastSeen
		e.lastSeen = time.Now()
		// при необходимости можно обновить r/burst: но надо аккуратно
		return e
	}

	lim := rate.NewLimiter(r, burst)
	e := &entry{
		limiter:  lim,
		lastSeen: time.Now(),
	}
	m.limiters[key] = e
	return e
}

// GetLimiterFor возвращает *rate.Limiter для указанного ключа, создавая новый с параметрами r,b
// если такого ещё нет. r задаётся в token/s (rate.Limit), burst — целое количество токенов.
func (m *Manager) GetLimiterFor(key string, r rate.Limit, burst int) *rate.Limiter {
	return m.getOrCreate(key, r, burst).limiter
}

// TryAllow — неблокирующая проверка (Allow).
// Возвращает true если разрешено (токен доступен), false если нет.
func (m *Manager) TryAllow(key string, r rate.Limit, burst int) bool {
	lim := m.GetLimiterFor(key, r, burst)
	return lim.Allow()
}

// Wait — блокирует до тех пор, пока не появится токен, или пока ctx не отменён.
// Это wrapper над limiter.Wait.
func (m *Manager) Wait(ctx context.Context, key string, r rate.Limit, burst int) error {
	lim := m.GetLimiterFor(key, r, burst)
	// обновляем lastSeen
	m.mu.Lock()
	if e, ok := m.limiters[key]; ok {
		e.lastSeen = time.Now()
	}
	m.mu.Unlock()
	return lim.Wait(ctx)
}

// ReserveN — резервирует n токенов и возвращает время ожидания и bool (если невозможно).
// Может быть полезно при пакетных операциях.
func (m *Manager) ReserveN(key string, r rate.Limit, burst, n int) (time.Duration, bool) {
	lim := m.GetLimiterFor(key, r, burst)
	res := lim.ReserveN(time.Now(), n)
	if !res.OK() {
		return 0, false
	}
	return res.DelayFrom(time.Now()), true
}

// cleanupLoop удаляет записи, не использовавшиеся дольше cleanupAfter.
func (m *Manager) cleanupLoop() {
	for {
		select {
		case <-m.cleanupTicker.C:
			now := time.Now()
			m.mu.Lock()
			for k, e := range m.limiters {
				if now.Sub(e.lastSeen) > m.cleanupAfter {
					delete(m.limiters, k)
				}
			}
			m.mu.Unlock()
		case <-m.closed:
			return
		}
	}
}

// Middleware — HTTP middleware, использующий keyGetter для получения ключа (IP, header и т.д.).
// Если Allow==false и wait==false — возвращаем 429.
// Если wait==true — ожидаем с ctx.Request.Context().
func (m *Manager) Middleware(next http.Handler, keyGetter func(r *http.Request) string, r rate.Limit, burst int, wait bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := keyGetter(req)
		lim := m.GetLimiterFor(key, r, burst)

		if wait {
			// Попытка дождаться токен (отменяется по ctx).
			if err := lim.Wait(req.Context()); err != nil {
				// ctx cancelled/timeout — обычно return 429 или 499
				http.Error(w, "rate limit: context cancelled", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, req)
			return
		}

		// Неблокирующая ветка — если нет токена, 429.
		if !lim.Allow() {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, req)
	})
}
