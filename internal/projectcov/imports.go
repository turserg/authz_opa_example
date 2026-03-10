package projectcov

import (
	_ "authz/gen/authz/v1"
	_ "authz/internal/app"
	_ "authz/internal/authz"
	_ "authz/internal/config"
	_ "authz/internal/policy"
	_ "authz/internal/storage/opastore"
	_ "authz/internal/storage/postgres"
	_ "authz/internal/transport/grpcserver"
	_ "authz/internal/transport/httpserver"
	_ "authz/internal/usecase/entitiesync"
	_ "authz/internal/usecase/entity"
)
