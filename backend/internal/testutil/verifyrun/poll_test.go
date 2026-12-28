package verifyrun

import (
	"errors"
	"testing"
	"time"
)

func TestPollUntilSuccessCountsAttempts(t *testing.T) {
	calls := 0
	attempts, ok, err := PollUntil(func() (bool, error) {
		calls++
		return calls >= 3, nil
	}, 10*time.Millisecond, 2*time.Second)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v — условие достигнуто на 3-й попытке", ok, err)
	}
	if attempts != 3 {
		t.Errorf("attempts = %d, ожидалось 3 — число попыток уходит в журнал", attempts)
	}
}

func TestPollUntilTimeout(t *testing.T) {
	start := time.Now()
	attempts, ok, err := PollUntil(func() (bool, error) { return false, nil }, 20*time.Millisecond, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("таймаут — не ошибка: %v", err)
	}
	if ok {
		t.Error("условие не достигнуто, а ok=true")
	}
	if attempts < 2 {
		t.Errorf("attempts = %d за 100мс с шагом 20мс — опрос не работает", attempts)
	}
	if time.Since(start) > time.Second {
		t.Error("опрос не остановился по таймауту")
	}
}

func TestPollUntilErrorAborts(t *testing.T) {
	boom := errors.New("стенд отказал")
	calls := 0
	attempts, ok, err := PollUntil(func() (bool, error) {
		calls++
		if calls == 2 {
			return false, boom
		}
		return false, nil
	}, 10*time.Millisecond, 2*time.Second)
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, ожидалась ошибка условия — она часть наблюдения", err)
	}
	if ok || attempts != 2 {
		t.Errorf("attempts=%d ok=%v — ошибка обязана прерывать ожидание", attempts, ok)
	}
}
