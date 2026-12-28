package verifyrun

import "time"

// PollUntil опрашивает cond до true или истечения timeout. Возвращает число попыток —
// оно уходит в поле `attempts` записи случая — и признак результата. Ошибка cond
// прерывает ожидание: она — часть наблюдения, а не повод молча ждать дальше.
//
// Это единственное место обвязки, где допустима пауза между попытками: фиксированные
// паузы в коде тестов — нарушение verify-by-spec на обоих уровнях, ожидание асинхронного
// результата идёт только через poll. Файл называется poll.go — scan_tests check-run.py
// освобождает poll-файлы от проверки пауз, потому что пауза здесь — работа самого помощника.
func PollUntil(cond func() (bool, error), interval, timeout time.Duration) (attempts int, ok bool, err error) {
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		attempts++
		done, err := cond()
		if err != nil {
			return attempts, false, err
		}
		if done {
			return attempts, true, nil
		}
		if time.Now().Add(interval).After(deadline) {
			return attempts, false, nil
		}
		time.Sleep(interval)
	}
}
