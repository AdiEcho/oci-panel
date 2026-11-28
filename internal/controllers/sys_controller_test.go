package controllers

import (
	"fmt"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestMFAChallengeIsBoundAndSingleUse(t *testing.T) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "OCI Panel", AccountName: "admin"})
	if err != nil {
		t.Fatal(err)
	}

	sc := &SysController{mfaChallenges: make(map[string]mfaChallenge)}
	ticket, err := sc.issueMFAChallenge("admin")
	if err != nil {
		t.Fatal(err)
	}

	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if sc.consumeMFAChallenge(ticket, "other-account", code, key.Secret()) {
		t.Fatal("MFA challenge was accepted for a different account")
	}
	if !sc.consumeMFAChallenge(ticket, "admin", code, key.Secret()) {
		t.Fatal("valid MFA challenge was rejected")
	}
	if sc.consumeMFAChallenge(ticket, "admin", code, key.Secret()) {
		t.Fatal("MFA challenge was accepted more than once")
	}
}

func TestMFAChallengeLocksAfterFailedAttempts(t *testing.T) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "OCI Panel", AccountName: "admin"})
	if err != nil {
		t.Fatal(err)
	}

	sc := &SysController{mfaChallenges: make(map[string]mfaChallenge)}
	ticket, err := sc.issueMFAChallenge("admin")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < mfaChallengeTries; i++ {
		if sc.consumeMFAChallenge(ticket, "admin", "000000", key.Secret()) {
			t.Fatal("invalid MFA code was accepted")
		}
	}
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if sc.consumeMFAChallenge(ticket, "admin", code, key.Secret()) {
		t.Fatal("MFA challenge remained usable after maximum failed attempts")
	}
}

func TestLoginFailuresAreRateLimitedAndClearedOnSuccess(t *testing.T) {
	sc := &SysController{loginFailures: make(map[string]loginFailure)}
	for i := 0; i < loginFailureLimit; i++ {
		sc.recordLoginFailure("admin")
	}
	if !sc.loginRateLimited("admin") {
		t.Fatal("login failures were not rate limited")
	}
	sc.clearLoginFailures("admin")
	if sc.loginRateLimited("admin") {
		t.Fatal("successful login did not clear the failure counter")
	}
}

func TestLoginFailureEvictionKeepsHotAccount(t *testing.T) {
	sc := &SysController{loginFailures: make(map[string]loginFailure)}

	// 先用噪声账号填满容量。
	for i := 0; i < maxLoginFailureEntries; i++ {
		sc.recordLoginFailure(fmt.Sprintf("noise-%d", i))
	}
	// 热门账号失败一次：容量已满，应淘汰 lastSeen 最旧的 noise-0，而不是随机丢一条。
	sc.recordLoginFailure("admin")
	if _, ok := sc.loginFailures["admin"]; !ok {
		t.Fatal("hot account was dropped when the failure map was full")
	}
	if _, ok := sc.loginFailures["noise-0"]; ok {
		t.Fatal("oldest entry was not the eviction victim")
	}

	// 持续刷噪声的同时反复失败：热门账号的计数必须一直保留。
	for i := 0; i < 100; i++ {
		sc.recordLoginFailure("admin")
		sc.recordLoginFailure(fmt.Sprintf("new-noise-%d", i))
	}
	if !sc.loginRateLimited("admin") {
		t.Fatal("a flood of random account names reset the hot account counter")
	}
	if len(sc.loginFailures) > maxLoginFailureEntries {
		t.Fatalf("failure map grew beyond capacity: %d", len(sc.loginFailures))
	}
}

func TestIPLoginFailuresAreRateLimitedAndCleared(t *testing.T) {
	sc := &SysController{ipLoginLimits: make(map[string]loginFailure)}
	for i := 0; i < ipFailureLimit; i++ {
		sc.recordIPLoginFailure("203.0.113.7")
	}
	if !sc.ipLoginRateLimited("203.0.113.7") {
		t.Fatal("per-IP login failures were not rate limited")
	}
	if sc.ipLoginRateLimited("203.0.113.8") {
		t.Fatal("per-IP limiter affected an unrelated address")
	}
	sc.clearIPLoginFailures("203.0.113.7")
	if sc.ipLoginRateLimited("203.0.113.7") {
		t.Fatal("successful login did not clear the per-IP counter")
	}
}

func TestIPLoginLimiterIsIndependentOfAccountLimiter(t *testing.T) {
	sc := &SysController{
		loginFailures: make(map[string]loginFailure),
		ipLoginLimits: make(map[string]loginFailure),
	}
	for i := 0; i < loginFailureLimit; i++ {
		sc.recordLoginFailure("admin")
	}
	if !sc.loginRateLimited("admin") {
		t.Fatal("account limiter did not trigger")
	}
	if sc.ipLoginRateLimited("203.0.113.7") {
		t.Fatal("account failures leaked into the per-IP limiter")
	}
}

func TestLoginFailureWindowExpires(t *testing.T) {
	sc := &SysController{loginFailures: make(map[string]loginFailure)}
	sc.loginFailures["admin"] = loginFailure{
		windowStart: time.Now().Add(-2 * loginFailureWindow),
		lastSeen:    time.Now().Add(-2 * loginFailureWindow),
		count:       loginFailureLimit,
	}
	if sc.loginRateLimited("admin") {
		t.Fatal("expired failure window was still rate limited")
	}
	if _, ok := sc.loginFailures["admin"]; ok {
		t.Fatal("expired entry was not pruned")
	}
}
