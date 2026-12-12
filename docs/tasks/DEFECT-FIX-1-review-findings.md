# DEFECT-FIX-1 — разбор ревью

## Ревью — DeepSeek, 2026-12-06 (ревью №56)

Реализация: Devin — `b34c9b0`. Постановка: [`DEFECT-FIX-1-product-defects-before-1.0.md`](DEFECT-FIX-1-product-defects-before-1.0.md).

**Вердикт: принято.** Пять дефектов исправлены и закрыты тестами с красными мутациями; полный unit 1712/1712, svelte-check 0/0.

## Проверено исполнением, не по описанию

- **FB-01 — смена пользователя.** `startInAppNotificationsPolling()` вызывает `reset()` при старте — baseline нового пользователя чистый. Тест «logout/login: первый refresh — baseline» зелёный. Мутация «убрать reset» → тест красный (handler вызван на уже-непрочитанном b1).
- **FB-02 — ошибка mark-read.** `markInAppNotificationRead()` ловит rejection, возвращает `boolean`; компонент показывает `notifications-mark-read-error`. Store-тест: `unreadCount` не меняется, `saved=false`; компонент-тест: error-line видна. Мутация «убрать catch» → тест красный (unhandled rejection).
- **FB-04 — read+mutate effect.** `newItems`/`consume` удалены; arrivals идут через `setInAppNotificationsArrivalHandler` в момент обнаружения. Тест: handler ровно один вызов на batch, повторный poll без новых arrivals не дублирует.
- **FB-10 — dialog semantics.** `role=dialog`, `aria-labelledby`, Esc-to-close, фокус в панель при открытии и возврат на bell. Тест «Escape closes and returns focus» зелёный. Мутация «убрать возврат фокуса» → тест красный.
- **FB-11 — воронка fade.** `black-hole-fade.ts` считает wall-clock от перехода armed — иммунен к throttle idle-кадров. 5 тестов с fake-rAF timestamps. Мутация «без детекции перехода» → красный 4/5 (только instant-ветка цела).
- **FB-03 (prerequisite)** — `resetInAppNotificationsState()` в beforeEach изолирует модульное состояние.

Прогон: `npx vitest run` — 167 файлов, **1712/1712**; `npm run check` — svelte-check **0 errors, 0 warnings**.

## Мелочи (не блокеры)

- 🟡 **Реестр: сводка «Сводка открытых находок» не обновлена.** Строки FB-01/02/03/04/10/11 в верхней таблице всё ещё «подтверждено чтением 06.12», хотя в детальных находках — «закрыто»/«частично закрыто». Раздел называется «открытых», а показывает закрытые — вводит в заблуждение.
- 🟡 **Реестр: нет хеша коммита.** Критерий 7 и правило 5 реестра требуют «хеш коммита» в закрытии; в статусах есть ссылка на DEFECT-FIX-1, но не `b34c9b0`.
- 🟢 Критерий 3 формулирует «компонентный тест» на toast, а тест — store-уровень (handler один раз). Суть «один arrival — один toast» покрыта (handler вызывается один раз + тривиальный layout-обработчик), но сам layout-toast в тесте не отрисован.
