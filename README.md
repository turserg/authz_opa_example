# authz

Go-сервис авторизации с gRPC, OPA (Rego) и PostgreSQL.

Целевой канал синхронизации сущностей - Kafka.
Текущий gRPC `EntityService` нужен в основном для тестирования и ручных проверок.
При старте сервис загружает все сущности из PostgreSQL в OPA `inmem` store.
Дальше `CheckPermission` читает данные из OPA store через Rego.
Дополнительно запущена фоновая синхронизация: раз в 5 секунд подтягиваются измененные записи (`updated_at + id` cursor) и точечно обновляются в OPA store.

Rego-схемы загружаются из `embed.FS` при старте приложения.
Файлы схем лежат в `internal/policy/schemas/*.rego`.
Добавление новой схемы для команды: добавить новый `.rego` файл в эту директорию.

Важно: синхронизация подтягивает вставки/обновления и soft-delete (через `deleted_at`).
Если сделать hard-delete напрямую в PostgreSQL (`DELETE FROM authz_entities`), такая запись не попадет в change feed.

## Требования

- Go 1.25+
- Docker (для локального PostgreSQL)

## Модель данных

В PostgreSQL используется таблица:
- `authz_entities`

Гарантируется уникальность сущности в рамках:
- `domain`
- `entity_type`
- `entity_id`

через `UNIQUE (domain, entity_type, entity_id)`.

Вся информация для авторизации хранится в `attributes` (`jsonb`), например:
- `author_subject` - автор сущности
- `allowed_subjects` - карта action -> список пользователей

## Запуск PostgreSQL

```bash
docker compose up -d postgres
```

## Применить миграцию

```bash
psql "postgres://authz:authz@localhost:5432/authz?sslmode=disable" \
  -f ./db/migrations/001_init_authz_schema.sql
```

## Запуск сервиса

```bash
go run ./cmd/server
```

По умолчанию:
- HTTP: `:8080`
- gRPC: `:9090`
- `DATABASE_URL=postgres://authz:authz@localhost:5432/authz?sslmode=disable`
- `SYNC_INTERVAL=5s`
- `SYNC_BATCH_SIZE=1000`

## Покрытие тестами

Покрытие считается по всему проекту (включая пакеты без собственных тестов).

Построить отчет и увидеть общий процент:

```bash
make cover
```

Проверить порог (по умолчанию `40%`):

```bash
make cover-check
```

Изменить порог:

```bash
make cover-check MIN_COVERAGE=45
```

HTML-отчет с деталями:

```bash
make cover-html
```

## gRPC Reflection

```bash
grpcurl -plaintext localhost:9090 list
```

## HTTP API

Проверка прав:

```bash
curl -sS -X POST http://localhost:8080/v1/permissions/check \
  -H 'Content-Type: application/json' \
  -d '{
    "subject":"user:author-1",
    "resource":{"type":"checklist","id":"cl-001"},
    "domain":"prod",
    "action":"read"
  }'
```

Batch проверка прав:

```bash
curl -sS -X POST http://localhost:8080/v1/permissions/check-batch \
  -H 'Content-Type: application/json' \
  -d '{
    "items":[
      {"key":"1","request":{"subject":"user:author-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}},
      {"key":"2","request":{"subject":"user:other-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}}
    ]
  }'
```

Upsert сущности:

```bash
curl -sS -X POST http://localhost:8080/v1/entities/upsert \
  -H 'Content-Type: application/json' \
  -d '{
    "domain":"prod",
    "resource":{"type":"checklist","id":"cl-001"},
    "attributes":{"author":"user:author-1","members":["user:viewer-1"]}
  }'
```

Delete сущности:

```bash
curl -sS -X POST http://localhost:8080/v1/entities/delete \
  -H 'Content-Type: application/json' \
  -d '{
    "domain":"prod",
    "resource":{"type":"checklist","id":"cl-001"}
  }'
```

## EntityService (тестовый путь)

Upsert сущности:

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{
    "domain":"prod",
    "resource":{"type":"checklist","id":"cl-001"},
    "attributes":{
      "title":"Onboarding checklist",
      "author_subject":"user:author-1",
      "allowed_subjects":{
        "read":["user:viewer-1"],
        "update":["user:editor-1"]
      }
    }
  }' \
  localhost:9090 authz.v1.EntityService/UpsertEntity
```

Delete сущности:

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"domain":"prod","resource":{"type":"checklist","id":"cl-001"}}' \
  localhost:9090 authz.v1.EntityService/DeleteEntity
```

## PermissionService

Автор checklist (allow):

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user:author-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Пользователь с прямой связью в `attributes.allowed_subjects.read` (allow):

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user:viewer-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Пользователь без доступа (deny):

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user:other-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Batch проверка прав:

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{
    "items":[
      {
        "key":"1",
        "request":{"subject":"user:author-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}
      },
      {
        "key":"2",
        "request":{"subject":"user:viewer-1","resource":{"type":"checklist","id":"cl-001"},"domain":"prod","action":"read"}
      }
    ]
  }' \
  localhost:9090 authz.v1.PermissionService/BatchCheckPermission
```
