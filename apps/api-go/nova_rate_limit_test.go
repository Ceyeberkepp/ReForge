package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Ceyeberkepp/ReForge/apps/api-go/internal/nova"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// dryRunApp returns an App whose DB never connects: queries fail, which the
// login handler treats as invalid credentials. That is enough to exercise
// the throttle/limiter wiring over real HTTP without a database server.
func dryRunApp(t *testing.T) *App {
	t.Helper()
	db, err := gorm.Open(postgres.Open("host=127.0.0.1 user=unused dbname=unused sslmode=disable"),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return &App{db: db}
}

func postLogin(t *testing.T, url, username string) (int, http.Header) {
	t.Helper()
	body := fmt.Sprintf(`{"username":%q,"password":"wrong-password"}`, username)
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode, resp.Header
}

// Live HTTP verification of the account lockout (issue #73): five failures
// return 401, the sixth attempt is 429 with Retry-After before any password
// work, and a different account from the same source is unaffected.
func TestLoginThrottleOverHTTP(t *testing.T) {
	saved := loginIPLimiter
	loginIPLimiter = nova.NewRateLimiterWithMaxKeys(20, 20.0/60, 10000)
	defer func() { loginIPLimiter = saved }()
	username := "throttle-http-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	defer failedLogins.clear(username)

	server := httptest.NewServer(http.HandlerFunc(dryRunApp(t).login))
	defer server.Close()

	for i := 1; i <= 5; i++ {
		if code, _ := postLogin(t, server.URL, username); code != http.StatusUnauthorized {
			t.Fatalf("failure %d: status = %d; want 401", i, code)
		}
	}
	code, header := postLogin(t, server.URL, username)
	if code != http.StatusTooManyRequests {
		t.Fatalf("sixth attempt: status = %d; want 429", code)
	}
	retry, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil || retry <= 0 || retry > 900 {
		t.Fatalf("Retry-After = %q; want seconds in (0,900]", header.Get("Retry-After"))
	}
	if code, _ := postLogin(t, server.URL, username+"-other"); code != http.StatusUnauthorized {
		t.Fatalf("other account: status = %d; want 401 (lockout is per-account)", code)
	}
}

// The Nova per-IP bucket caps spraying across usernames from one source,
// which the per-account lockout alone cannot.
func TestLoginIPBucketCapsSpraying(t *testing.T) {
	saved := loginIPLimiter
	loginIPLimiter = nova.NewRateLimiterWithMaxKeys(20, 20.0/60, 10000)
	defer func() { loginIPLimiter = saved }()
	// Burn 19 of 20 tokens for the loopback source the test server sees.
	for i := 0; i < 19; i++ {
		if !loginIPLimiter.Allow("127.0.0.1") {
			t.Fatalf("token %d unexpectedly refused", i)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(dryRunApp(t).login))
	defer server.Close()
	uniq := strconv.FormatInt(time.Now().UnixNano(), 10)
	defer func() {
		failedLogins.clear("spray-a-" + uniq)
		failedLogins.clear("spray-b-" + uniq)
	}()
	if code, _ := postLogin(t, server.URL, "spray-a-"+uniq); code != http.StatusUnauthorized {
		t.Fatalf("20th attempt: status = %d; want 401", code)
	}
	code, header := postLogin(t, server.URL, "spray-b-"+uniq)
	if code != http.StatusTooManyRequests {
		t.Fatalf("21st attempt (new username): status = %d; want 429", code)
	}
	if retry, err := strconv.Atoi(header.Get("Retry-After")); err != nil || retry < 1 {
		t.Fatalf("Retry-After = %q; want >= 1", header.Get("Retry-After"))
	}
}

// Buckets key on the TCP peer only: X-Forwarded-For cannot mint fresh
// buckets, and a different peer gets its own bucket.
func TestAllowUnauthKeysOnPeerNotForwardedFor(t *testing.T) {
	limiter := nova.NewRateLimiterWithMaxKeys(2, 0.001, 100)
	mk := func(remote, xff string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/x", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	for i := 0; i < 2; i++ {
		if !allowUnauth(httptest.NewRecorder(), mk("203.0.113.7:1111", "198.51.100.1"), limiter, "slow down") {
			t.Fatalf("attempt %d unexpectedly refused", i)
		}
	}
	rec := httptest.NewRecorder()
	if allowUnauth(rec, mk("203.0.113.7:2222", "198.51.100.99"), limiter, "slow down") {
		t.Fatal("spoofed X-Forwarded-For minted a fresh bucket")
	}
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("refusal = %d Retry-After=%q; want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}
	if !allowUnauth(httptest.NewRecorder(), mk("203.0.113.8:1111", ""), limiter, "slow down") {
		t.Fatal("different peer must get its own bucket")
	}
}

// Enroll and register refuse with 429 before touching the database once
// their per-IP bucket is empty (nil DB proves ordering).
func TestEnrollAndRegisterLimitedBeforeDatabase(t *testing.T) {
	t.Setenv("REFORGE_AGENT_TRUSTED_PROXY_IPS", "192.0.2.1")
	savedEnroll, savedRegister := enrollIPLimiter, registerIPLimiter
	enrollIPLimiter = nova.NewRateLimiterWithMaxKeys(1, 0.001, 100)
	registerIPLimiter = nova.NewRateLimiterWithMaxKeys(1, 0.001, 100)
	defer func() { enrollIPLimiter, registerIPLimiter = savedEnroll, savedRegister }()
	enrollIPLimiter.Allow("192.0.2.1")
	registerIPLimiter.Allow("192.0.2.1")

	app := &App{}
	enrollReq := httptest.NewRequest(http.MethodPost, "/api/agents/enroll",
		strings.NewReader(`{"token":"`+strings.Repeat("a", 43)+`"}`))
	enrollReq.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	app.enrollEndpoint(rec, enrollReq)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("enroll status = %d; want 429", rec.Code)
	}

	registerReq := httptest.NewRequest(http.MethodPost, "/api/hosts/register",
		strings.NewReader(`{"hostname":"NEW-TEST"}`))
	rec = httptest.NewRecorder()
	app.registerHost(rec, registerReq)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("register status = %d; want 429", rec.Code)
	}
}

func TestLoginRetryAfter(t *testing.T) {
	l := loginFailures{entries: map[string]loginFailure{}}
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		l.fail("alice", now)
	}
	if got := l.retryAfter("alice", now); got != 0 {
		t.Fatalf("retryAfter before lockout = %v; want 0", got)
	}
	l.fail("alice", now)
	if got := l.retryAfter(" ALICE ", now.Add(time.Minute)); got != 14*time.Minute {
		t.Fatalf("retryAfter = %v; want 14m", got)
	}
	if got := l.retryAfter("alice", now.Add(16*time.Minute)); got != 0 {
		t.Fatalf("retryAfter after window = %v; want 0", got)
	}
}
