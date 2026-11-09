package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	Iterations = 1000
	h, err := HashPassword("hunter2")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := CheckPassword(h, "hunter2"); !ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if ok, _ := CheckPassword(h, "hunter3"); ok {
		t.Fatal("wrong password accepted")
	}
	if _, err := CheckPassword("garbage", "x"); err == nil {
		t.Fatal("malformed hash accepted")
	}
	h2, _ := HashPassword("hunter2")
	if h == h2 {
		t.Fatal("hash not salted")
	}
}

func TestSignature(t *testing.T) {
	body := []byte(`{"temperature":22.41}`)
	sig := Sign("secret", body)
	if !VerifySignature("secret", body, sig) {
		t.Fatal("valid signature rejected")
	}
	if VerifySignature("secret", body, strings.ToUpper(sig)) {
		t.Fatal("uppercase hex accepted")
	}
	if VerifySignature("other", body, sig) || VerifySignature("secret", []byte(`{"temperature":22.42}`), sig) {
		t.Fatal("bad signature accepted")
	}
	if VerifySignature("secret", body, "zz") {
		t.Fatal("non-hex accepted")
	}
}

func TestThrottle(t *testing.T) {
	th := NewThrottle(3, time.Minute)
	now := time.Unix(1000, 0)
	for range 3 {
		if th.Blocked("k", now) {
			t.Fatal("blocked too early")
		}
		th.Fail("k", now)
	}
	if !th.Blocked("k", now) {
		t.Fatal("not blocked")
	}
	if th.Blocked("other", now) {
		t.Fatal("other key blocked")
	}
	if th.Blocked("k", now.Add(time.Minute)) {
		t.Fatal("still blocked after window")
	}
}

func TestRandom(t *testing.T) {
	if len(GenerateSecret()) != 32 || len(GeneratePassword()) != 20 {
		t.Fatal("wrong length")
	}
	if NewSessionToken() == NewSessionToken() {
		t.Fatal("tokens repeat")
	}
}
