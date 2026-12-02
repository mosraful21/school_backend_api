package middleware

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"school-backend-api/utils"

	"github.com/redis/go-redis/v9"
)

func RateLimit(client *redis.Client, limit int, window time.Duration, prefix string) func(http.Handler) http.Handler {
	script := redis.NewScript(`
        local n = redis.call("INCR", KEYS[1])
        if n == 1 then redis.call("EXPIRE", KEYS[1], ARGV[1]) end
        local ttl = redis.call("TTL", KEYS[1])
        return {n, ttl}
    `)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if client == nil || limit <= 0 || window <= 0 {
				utils.Error(w, http.StatusServiceUnavailable, "rate limiter unavailable")
				return
			}
			ip := clientIP(r)
			bucket := time.Now().Unix() / int64(window.Seconds())
			key := fmt.Sprintf("ratelimit:%s:%s:%d", prefix, ip, bucket)
			result, err := script.Run(context.WithoutCancel(r.Context()), client, []string{key}, int(window.Seconds())).Slice()
			if err != nil || len(result) < 2 {
				utils.Error(w, http.StatusServiceUnavailable, "rate limiter unavailable")
				return
			}
			count, _ := strconv.ParseInt(fmt.Sprint(result[0]), 10, 64)
			ttl, _ := strconv.ParseInt(fmt.Sprint(result[1]), 10, 64)
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
			remaining := limit - int(count)
			if remaining < 0 {
				remaining = 0
			}
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
			if count > int64(limit) {
				if ttl > 0 {
					w.Header().Set("Retry-After", strconv.FormatInt(ttl, 10))
				}
				utils.Error(w, http.StatusTooManyRequests, "too many requests; please try again later")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}
