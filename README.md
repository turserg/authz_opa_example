# authz

Базовый Go-сервис для будущей интеграции авторизации через OPA.

## Требования

- Go 1.22+

## Запуск

```bash
go run ./cmd/server
```

По умолчанию сервис слушает:
- HTTP: `:8080`
- gRPC: `:9090`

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
