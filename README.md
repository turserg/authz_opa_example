# authz

Go-сервис авторизации с gRPC `CheckPermission`, OPA (Rego) и PostgreSQL-хранилищем данных по сущностям.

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

## Заполнить пример данных (checklist)

```bash
psql "postgres://authz:authz@localhost:5432/authz?sslmode=disable" <<'SQL'
INSERT INTO authz_entities (domain, entity_type, entity_id, attributes)
VALUES (
  'prod',
  'checklist',
  'cl-001',
  '{
    "title":"Onboarding checklist",
    "author_subject":"user:author-1",
    "allowed_subjects":{
      "read":["user:viewer-1"],
      "update":["user:editor-1"]
    }
  }'::jsonb
)
ON CONFLICT (domain, entity_type, entity_id) DO NOTHING;
SQL
```

## Запуск сервиса

```bash
go run ./cmd/server
```

По умолчанию:
- HTTP: `:8080`
- gRPC: `:9090`
- `DATABASE_URL=postgres://authz:authz@localhost:5432/authz?sslmode=disable`
- `POLICY_PATH=./policies/authz.rego`

## gRPC Reflection

```bash
grpcurl -plaintext localhost:9090 list
```

## Проверка CheckPermission

Автор checklist (allow):

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user:author-1","resource":{"type":"checklist","id":"cl-001"},"action":"read","context":{"domain":"prod"}}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Пользователь с прямой связью в `attributes.allowed_subjects.read` (allow):

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user:viewer-1","resource":{"type":"checklist","id":"cl-001"},"action":"read","context":{"domain":"prod"}}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Пользователь без доступа (deny):

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user:other-1","resource":{"type":"checklist","id":"cl-001"},"action":"read","context":{"domain":"prod"}}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```
