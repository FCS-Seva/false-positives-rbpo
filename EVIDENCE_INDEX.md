# Индекс свидетельств

Мы дважды проверили «Точку помощи» с PostgreSQL 18.7. В обоих запусках прошли 12 тестов верхнего уровня и 17 вложенных сценариев. Результаты доступны в [первом журнале](artefacts/go-test.jsonl) и [повторном журнале](artefacts/go-test-repeat.jsonl). Ни один именованный тест не пропущен.

## Версия и стенд

| Объект | Данные проверки |
| --- | --- |
| Код сборки | `1d7b78ce8ab0f2509e5905532a2f2dcd21def4cd`. [Параметры сборки](artefacts/run.txt) |
| Повторный запуск | `e42995494389d9526f06047fb6663e6b14b9d747`. [Тесты, ответы API и время входа](artefacts/local-run.json) |
| Образ API | Linux ARM64, `sha256:9282c8134c3cd13c048e7165d3ce0fc6accb2b26ae160b823a6acd3a8ad2cf3b` |
| Среда | [Docker Compose](compose.yaml), отдельная база, учебные аккаунты. [Проверка запуска](artefacts/stand.txt) |

Хеши коммитов в отчётах относятся к локальной истории до переноса кода. Мы сверили с проектом все 26 файлов из `source_files_sha256` в [отчёте ZAP](artefacts/dast-passive.json). Все SHA-256 совпали. Контрольные суммы сценария показа и самих отчётов собраны в [манифесте](artefacts/manifest.json). Хеш текущего коммита можно вывести командой `git rev-parse HEAD`.

## Требования и результаты

В первом столбце указаны номера из [требований](SECURITY_REQUIREMENTS.md#связи-и-проверки), [модели угроз](THREAT_MODEL.md#угрозы-и-приоритеты) и [проектных решений](DESIGN_DECISIONS.md). Ссылки на тесты ведут к проверкам в коде, ссылки на результаты — к событиям в журнале.

| Связь | Проверка | Результат |
| --- | --- | --- |
| E-01 · SR-01 · T-01 · D-01 | [Вход и отзыв сессии](internal/api/integration_test.go#L152), [срок JWT](internal/api/jwt_test.go#L53) | После выхода и смены роли прежний токен даёт `401`. [Проверка сессии](artefacts/go-test-repeat.jsonl#L36) и [проверка срока](artefacts/go-test-repeat.jsonl#L124) прошли. При недоступности базы [получили 503](artefacts/go-test-repeat.jsonl#L116). |
| E-02 · SR-02 · T-02, T-06 · D-02, D-03 | [Доступ к карточке](internal/api/integration_test.go#L28) и [назначение](internal/api/ticket_workflow_test.go) | Автор получил `200`. Чужая и отсутствующая карточки дали [одинаковый ответ 404](artefacts/go-test-repeat.jsonl#L32). Из двух специалистов карточку прочитал только назначенный. |
| E-03 · SR-03 · T-03 · D-02 | [Заметки и общая переписка](internal/api/ticket_workflow_test.go#L11) | Автор получил `403` при чтении заметок. Ответственный специалист прочитал их и после закрытия. [Результат](artefacts/go-test-repeat.jsonl#L128) |
| E-04 · SR-04 · T-04 · D-02 | [Подмена автора в теле запроса](internal/api/integration_test.go#L201) | Запрос с `author_id` вернул `400`, таблица не изменилась. С темой и описанием сервер создал заявку и вернул `201`. [Результат](artefacts/go-test-repeat.jsonl#L108) |
| E-05 · SR-05 · T-05, T-09 · D-03 | [Повторное открытие](internal/api/ticket_workflow_test.go#L70) и [сбой записи истории](internal/api/ticket_workflow_test.go#L137) | Старая команда закрытия получила [409](artefacts/go-test-repeat.jsonl#L128). При ошибке записи сервер вернул [503](artefacts/go-test-repeat.jsonl#L136). Статус, версия и история сохранились. |
| E-06 · SR-06 · T-06 · D-03 | [Одновременное назначение](internal/api/ticket_workflow_test.go#L96) | Два специалиста одновременно попытались взять одну заявку. Один получил `200`, второй `409`. В истории одно назначение. [Результат](artefacts/go-test-repeat.jsonl#L132) |
| E-07 · SR-07 · T-07 · D-04 | [Параметры SQL](internal/api/tickets.go) и [проверка ввода](internal/api/integration_test.go#L201) | Строка с SQL сохранилась как текст. Некорректный номер дал `400`. Тело больше 32 КиБ дало `413` без записи. [Результат](artefacts/go-test-repeat.jsonl#L108) |
| E-08 · SR-08 · T-08 · D-01 | [Соль и проверка хеша](internal/password/password_test.go), [подготовка аккаунтов](internal/api/integration_test.go#L243) | У четырёх аккаунтов с одинаковым паролем разные хеши. Повторная подготовка завершила прежние сессии и сохранила заявку. [Пароли](artefacts/go-test-repeat.jsonl#L23) · [Аккаунты](artefacts/go-test-repeat.jsonl#L112) |

## Автоматические проверки

| Проверка | Первичный результат | Где разобрали |
| --- | --- | --- |
| A-01. Сборка, тесты и проверка доступа | [Локальный запуск](artefacts/local-run.json), [сценарий доступа](scripts/demo_access.py) | [Версия заявки](FINDINGS.md#f-01) и [откат транзакции](FINDINGS.md#f-03) |
| A-02. Статический анализ | [gosec](artefacts/sast.json) | [Журнал запуска](FINDINGS.md#f-04) |
| A-03. Поиск секретов | [История Git](artefacts/gitleaks.json), [файлы отчётов](artefacts/gitleaks-reports.json) | [Контрольные суммы](FINDINGS.md#f-07) |
| A-04. Зависимости | [Trivy по go.mod](artefacts/sca.json), [пакеты сборки](artefacts/go-packages.txt) | [Применимость к обеим программам](FINDINGS.md#f-05) |
| A-05. Контейнер | [Образ](artefacts/image-scan.json), [база Trivy](artefacts/trivy-db.txt) | [Системные пакеты](FINDINGS.md#f-06) |
| A-06. Пассивный DAST | [ZAP](artefacts/dast-passive.json), [сверка маршрутов](artefacts/routes.json) | [Границы проверки](FINDINGS.md#f-02) |
| A-07. Состав образа | [SBOM CycloneDX](artefacts/sbom.cdx.json) | [Состав и зависимости](FINDINGS.md#f-05) |

## Воспроизведение

Начните с [запуска стенда](RUNNING.md#первый-запуск). В том же терминале выполните `python3 scripts/demo_access.py`. Семь ожидаемых кодов по порядку — `200 200 201 200 404 200 401`. Для [интеграционных тестов](RUNNING.md#тесты) нужна отдельная тестовая база. Сценарии очищают её таблицы.

В [конфигурации CI](.github/workflows/verification.yml) описаны повторные проверки для каждого коммита. Сохранённые здесь журналы получены локально. Для другой версии нужно сверить входные файлы, образ и повторить проверки изменённых свойств. [Вывод о выпуске](RELEASE_DECISION.md)
