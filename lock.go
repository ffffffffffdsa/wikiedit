package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// lockSingleInstance는 path에 배타적 잠금을 건다. 이미 다른 크롤러가 잠갔으면 에러.
// 프로세스가 죽으면 OS가 잠금을 자동으로 풀어서, 비정상 종료 후에도 다시 켤 수 있다.
func lockSingleInstance(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		b, _ := os.ReadFile(path)
		f.Close()
		pid := strings.TrimSpace(string(b))
		return nil, fmt.Errorf("크롤러가 이미 실행 중입니다 (PID %s). 그쪽을 먼저 끄세요", pid)
	}
	f.Truncate(0)
	f.WriteString(strconv.Itoa(os.Getpid()))
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
