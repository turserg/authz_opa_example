# authz

Базовый Go-сервис авторизации с проверкой прав через OPA (Rego).

## Требования

- Go 1.25+

## Запуск

```bash
go run ./cmd/server
```

По умолчанию сервис слушает:
- HTTP: `:8080`
- gRPC: `:9090`

Переменные окружения:
- `PORT` - HTTP порт (default `8080`)
- `GRPC_PORT` - gRPC порт (default `9090`)
- `POLICY_PATH` - путь до Rego policy (default `./policies/authz.rego`)

## Проверка

```bash
curl http://localhost:8080/healthz
```

Ожидаемый ответ:

```json
{"status":"ok"}
```

## gRPC: CheckPermission

Reflection включен, поэтому список ручек можно получить так:

```bash
grpcurl -plaintext localhost:9090 list
```

Пример вызова:

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"admin","resource":"document:123","action":"read"}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Ожидаемый ответ:

```json
{
  "allowed": true,
  "reason": "subject has administrator access"
}
```

Пример deny:

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user-1","resource":"document:123","action":"write"}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```

Пример allow для public ресурса:

```bash
grpcurl -plaintext \
  -import-path ./api/proto \
  -proto authz/v1/permission.proto \
  -d '{"subject":"user-1","resource":"public:faq","action":"read"}' \
  localhost:9090 authz.v1.PermissionService/CheckPermission
```
