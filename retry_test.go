package main

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func deterministicGitHubRetry() *githubRetry {
	r := newGitHubRetry()
	r.jitter = func(window time.Duration) time.Duration { return 3 * window / 4 }
	return r
}

func githubRetryResponse(status int, header http.Header) (FetchResult[[]byte], http.Header) {
	return FetchResult[[]byte]{Meta: classifyHTTP(status, header, time.Now())}, header
}

func TestGitHubRetryAfterUsesServerDelay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		header func(time.Time) http.Header
		wait   time.Duration
	}{
		{"seconds", 429, func(time.Time) http.Header {
			return http.Header{"Retry-After": {"2"}}
		}, 2 * time.Second},
		{"HTTP date on classified 403", 403, func(now time.Time) http.Header {
			return http.Header{"Retry-After": {now.Add(2 * time.Second).UTC().Format(http.TimeFormat)}}
		}, 2 * time.Second},
		{"later reset", 429, func(now time.Time) http.Header {
			return http.Header{"Retry-After": {"1"}, "X-Ratelimit-Reset": {strconv.FormatInt(now.Add(3*time.Second).Unix(), 10)}}
		}, 3 * time.Second},
		{"service unavailable", 503, func(now time.Time) http.Header {
			return http.Header{"Retry-After": {"2"}, "X-Ratelimit-Reset": {strconv.FormatInt(now.Add(time.Hour).Unix(), 10)}}
		}, 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := deterministicGitHubRetry()
				started := time.Now()
				calls := 0
				result, header := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
					calls++
					if calls == 1 {
						return githubRetryResponse(tc.status, tc.header(started))
					}
					return githubRetryResponse(http.StatusOK, http.Header{"Etag": {`"current"`}})
				})
				if elapsed := time.Since(started); calls != 2 || elapsed != tc.wait || result.Meta.Status != FetchOK || header.Get("ETag") != `"current"` {
					t.Fatalf("calls=%d, elapsed=%v, result=%+v, header=%v; want 2, %v, OK with final ETag", calls, elapsed, result.Meta, header, tc.wait)
				}
			})
		})
	}
}

func TestGitHubRetryBackoffIsExponentialAndBounded(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
	}{
		{"server errors", []int{500, 502, 503}},
		{"network and timeout", []int{0, 408, 504}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := deterministicGitHubRetry()
				started := time.Now()
				var attempts []time.Duration
				result, header := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
					i := len(attempts)
					attempts = append(attempts, time.Since(started))
					if i >= len(tc.statuses) {
						t.Fatal("exceeded retry limit")
					}
					return githubRetryResponse(tc.statuses[i], http.Header{"X-Github-Request-Id": {"AAA:BBB:" + strconv.Itoa(i)}})
				})
				want := []time.Duration{0, 187500 * time.Microsecond, 562500 * time.Microsecond}
				if !reflect.DeepEqual(attempts, want) || result.Meta.HTTPStatus != tc.statuses[2] || header.Get("X-GitHub-Request-Id") != "AAA:BBB:2" {
					t.Fatalf("attempts=%v, result=%+v, header=%v; want attempts %v and final response", attempts, result.Meta, header, want)
				}
			})
		})
	}
}

func TestGitHubRetryDoesNotRetryPermissionErrorsOrMalformed200(t *testing.T) {
	for _, tc := range []struct {
		code   int
		status FetchStatus
	}{
		{http.StatusUnauthorized, FetchUnauthorized},
		{http.StatusForbidden, FetchForbidden},
		{http.StatusOK, FetchTransientError},
		{http.StatusNotModified, FetchNotModified},
		{http.StatusNotFound, FetchUnavailable},
	} {
		t.Run(strconv.Itoa(tc.code), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := deterministicGitHubRetry()
				started := time.Now()
				calls := 0
				result, _ := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
					calls++
					resp, headers := githubRetryResponse(tc.code, nil)
					if tc.code == http.StatusOK {
						// A successful status with an unusable body must not be retried.
						resp.Meta.Status = FetchTransientError
					}
					return resp, headers
				})
				if elapsed := time.Since(started); calls != 1 || elapsed != 0 || result.Meta.Status != tc.status || result.Meta.Status.DefaultAction() != ActionKeep {
					t.Fatalf("calls=%d, elapsed=%v, result=%+v; want one immediate %s preserving data", calls, elapsed, result.Meta, tc.status)
				}
			})
		})
	}
}

func TestGitHubRetryWaitBudgetIsCumulativeAndExcludesHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		started := time.Now()
		calls := 0
		result, header := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
			calls++
			time.Sleep(10 * time.Second) // Simulated transport, not backoff.
			return githubRetryResponse(429, http.Header{"Retry-After": {"3"}})
		})
		if elapsed := time.Since(started); calls != 2 || elapsed != 23*time.Second || result.Meta.Status != FetchRateLimited || header.Get("Retry-After") != "3" {
			t.Fatalf("calls=%d, elapsed=%v, result=%+v, header=%v; want 2, 23s, final 429", calls, elapsed, result.Meta, header)
		}
	})
}

func TestGitHubRetryResetHoldStopsOtherWorkersInItsBucket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		started := time.Now()
		reset := started.Add(time.Minute)
		var workers sync.WaitGroup
		release := make(chan struct{})
		// An in-flight sibling can finish, but its shorter hold cannot replace
		// the longer reset. A full HTTP attempt must not lock the shared gate.
		workers.Go(func() {
			r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
				<-release
				return githubRetryResponse(429, http.Header{"Retry-After": {"1"}})
			})
		})
		synctest.Wait()
		limited, header := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
			return githubRetryResponse(429, http.Header{
				"X-Ratelimit-Reset":   {strconv.FormatInt(reset.Unix(), 10)},
				"X-Github-Request-Id": {"AA:BB:CC"},
			})
		})
		close(release)
		workers.Wait()
		if time.Since(started) != 0 || limited.Meta.Status != FetchRateLimited || !limited.Meta.RateResetAt.Equal(reset) || header == nil || !strings.Contains(limited.Meta.Err().Error(), "AA:BB:CC") {
			t.Fatalf("long reset must immediately return original safe diagnostic and response headers: %+v, %v", limited.Meta, header)
		}
		for range 4 {
			workers.Go(func() {
				result, headers := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
					t.Error("worker tried HTTP during long shared rate hold")
					return githubRetryResponse(200, nil)
				})
				if result.Meta != limited.Meta || headers != nil {
					t.Errorf("held worker received %+v, %v; want original diagnostic with no headers", result.Meta, headers)
				}
			})
		}
		workers.Wait()
		for _, independent := range []*githubRetry{deterministicGitHubRetry(), r} {
			if independent == r {
				time.Sleep(time.Minute)
			}
			result, _ := independent.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
				return githubRetryResponse(200, nil)
			})
			if result.Meta.Status != FetchOK {
				t.Errorf("another bucket or expired rate limit must not block HTTP: %+v", result.Meta)
			}
		}
	})
}

func TestGitHubRetryLongHoldInterruptsExistingWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		started := time.Now()
		done := make(chan FetchMeta, 1)
		go func() {
			calls := 0
			result, _ := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
				calls++
				if calls > 1 {
					t.Error("waiter retried into a shared rate hold")
				}
				return githubRetryResponse(503, http.Header{"Retry-After": {"3"}})
			})
			done <- result.Meta
		}()
		synctest.Wait()
		limited, _ := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
			return githubRetryResponse(429, http.Header{"Retry-After": {"9"}})
		})
		if got := <-done; time.Since(started) != 0 || got != limited.Meta {
			t.Fatalf("waiter did not immediately return shared rate diagnostic: %+v", got)
		}
	})
}

func TestGitHubRetryCancellationDuringWaitAndSubsequentCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		started := time.Now()
		calls := 0
		attempt := func() (FetchResult[[]byte], http.Header) {
			calls++
			return githubRetryResponse(500, http.Header{"X-Github-Request-Id": {"AA:BB:CC"}})
		}
		result, header := r.run(ctx, attempt)
		if calls != 1 || time.Since(started) != 10*time.Millisecond || !errors.Is(ctx.Err(), context.DeadlineExceeded) || result.Meta.HTTPStatus != 500 || header == nil {
			t.Fatalf("cancelled wait: calls=%d, elapsed=%v, context=%v, response=%+v, headers=%v", calls, time.Since(started), ctx.Err(), result.Meta, header)
		}
		result, header = r.run(ctx, attempt)
		if calls != 1 || result.Meta.HTTPStatus != 0 || header != nil {
			t.Fatalf("already cancelled call attempted HTTP: calls=%d, response=%+v, headers=%v", calls, result.Meta, header)
		}
	})
}

func TestGitHubRetryCancellationDuringAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := time.Now()
		calls := 0
		result, _ := r.run(ctx, func() (FetchResult[[]byte], http.Header) {
			calls++
			cancel()
			return githubRetryResponse(0, nil)
		})
		if calls != 1 || time.Since(started) != 0 || !errors.Is(ctx.Err(), context.Canceled) || result.Meta.HTTPStatus != 0 {
			t.Fatalf("cancelled attempt: calls=%d, elapsed=%v, context=%v, response=%+v", calls, time.Since(started), ctx.Err(), result.Meta)
		}
	})
}

func TestGitHubRetryFinalRateLimitStillHoldsBucket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		ctx := context.Background()
		calls := 0
		r.run(ctx, func() (FetchResult[[]byte], http.Header) {
			calls++
			return githubRetryResponse(429, nil)
		})
		if calls != 3 {
			t.Fatalf("calls=%d, want 3 attempts", calls)
		}
		started := time.Now()
		result, _ := r.run(ctx, func() (FetchResult[[]byte], http.Header) {
			return githubRetryResponse(200, nil)
		})
		if elapsed := time.Since(started); elapsed != 750*time.Millisecond || result.Meta.Status != FetchOK {
			t.Fatalf("elapsed=%v, response=%+v; want 750ms hold after final rate-limit response then OK", elapsed, result.Meta)
		}
	})
}

func TestGitHubRetryRunOnceWaitsAndPublishesWithoutRetrying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		ctx := context.Background()
		started := time.Now()
		calls := 0
		r.runOnce(ctx, func() (FetchResult[[]byte], http.Header) {
			calls++
			return githubRetryResponse(429, http.Header{"Retry-After": {"1"}})
		})
		if calls != 1 || time.Since(started) != 0 {
			t.Fatalf("runOnce retried: calls=%d, elapsed=%v", calls, time.Since(started))
		}
		limited, header := r.runOnce(ctx, func() (FetchResult[[]byte], http.Header) {
			calls++
			return githubRetryResponse(429, http.Header{"Retry-After": {"9"}})
		})
		blocked, blockedHeader := r.run(ctx, func() (FetchResult[[]byte], http.Header) {
			calls++
			return githubRetryResponse(200, nil)
		})
		if elapsed := time.Since(started); calls != 2 || elapsed != time.Second || header.Get("Retry-After") != "9" || blocked.Meta != limited.Meta || blockedHeader != nil {
			t.Fatalf("calls=%d, elapsed=%v, limited=%+v, blocked=%+v; one gated attempt must publish the new hold", calls, elapsed, limited.Meta, blocked.Meta)
		}
	})
}

func TestGitHubRetryOverflowingRetryAfterDoesNotSendAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := deterministicGitHubRetry()
		started := time.Now()
		calls := 0
		result, _ := r.run(context.Background(), func() (FetchResult[[]byte], http.Header) {
			calls++
			return githubRetryResponse(429, http.Header{"Retry-After": {strings.Repeat("9", 30)}})
		})
		if calls != 1 || time.Since(started) != 0 || result.Meta.Status != FetchRateLimited {
			t.Fatalf("overflowing delta seconds must suppress further attempts: attempts=%d, result=%+v", calls, result.Meta)
		}
	})
}
