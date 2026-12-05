package main

import (
	"path/filepath"
	"testing"
)

func TestLockSingleInstance(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := lockSingleInstance(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockSingleInstance(p); err == nil {
		t.Fatal("두 번째 잠금이 성공하면 안 됨")
	} else {
		t.Log(err)
	}
	unlock()
	u2, err := lockSingleInstance(p)
	if err != nil {
		t.Fatal("풀린 뒤엔 잠글 수 있어야 함:", err)
	}
	u2()
}
