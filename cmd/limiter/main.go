package main

import (
	"awesomeProject/internal/shratelimiter"
	"net"
	"net/http"
	"time"

	"golang.org/x/time/rate"
)

const H_PORT string = ":8088"

func ipKey(r *http.Request) string {
	// Простая логика: X-Forwarded-For или RemoteAddr (парсинг)
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		// берём первый
		return xf
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func main() {
	// Удалять записи неактивных ключей через 10 минут, проверять каждую 1 минуту
	m := shratelimiter.NewShardedManager(64, 10*time.Minute, 1*time.Minute)
	defer m.Close()

	// limit: 5 запросов в секунду, burst 10
	ratePerSec := rate.Every(time.Minute / time.Duration(10))
	burst := 20

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	mux.HandleFunc("/test", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Some test"))
	})

	http.ListenAndServe(H_PORT, m.Middleware(mux, ipKey, ratePerSec, burst, false))
}
